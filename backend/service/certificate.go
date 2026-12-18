package service

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-acme/lego/v4/certcrypto"
	"golang.org/x/net/idna"
	"gorm.io/gorm"

	"x-ui/backend/model"
	"x-ui/proxy"
)

var (
	ErrCertificateNotFound   = errors.New("证书不存在")
	ErrCertificateNameExists = errors.New("名称已存在")
	ErrCertificateInvalid    = errors.New("证书信息有误")
	ErrCertificateInUse      = errors.New("证书正在被协议或面板使用")
	ErrCertificateBusy       = errors.New("证书正在申请中")
	// ErrCertificateDomainsInUse 表示新域名不再覆盖引用该证书的入站的 server_name
	ErrCertificateDomainsInUse = errors.New("有协议使用的域名不在新的域名列表中")
)

type CertSource string

const (
	CertACME   CertSource = "acme"
	CertUpload CertSource = "upload"
)

type CertKeyType string

const (
	KeyEC256   CertKeyType = "ec256"
	KeyEC384   CertKeyType = "ec384"
	KeyRSA2048 CertKeyType = "rsa2048"
	KeyRSA4096 CertKeyType = "rsa4096"
)

func (k CertKeyType) lego() (certcrypto.KeyType, bool) {
	switch k {
	case KeyEC256:
		return certcrypto.EC256, true
	case KeyEC384:
		return certcrypto.EC384, true
	case KeyRSA2048:
		return certcrypto.RSA2048, true
	case KeyRSA4096:
		return certcrypto.RSA4096, true
	}
	return "", false
}

// CertStatus 是证书内容的状态，申请任务是否在运行另由 Issuing 表示
type CertStatus string

const (
	CertPending  CertStatus = "pending"
	CertValid    CertStatus = "valid"
	CertExpiring CertStatus = "expiring"
	CertExpired  CertStatus = "expired"
)

const certExpiringWithin = 7 * 24 * time.Hour

func newCertStatus(c *model.Certificate, now time.Time) CertStatus {
	switch {
	case c.CertPEM == "" || c.NotAfter == nil:
		return CertPending
	case !now.Before(*c.NotAfter):
		return CertExpired
	case c.NotAfter.Sub(now) <= certExpiringWithin:
		return CertExpiring
	default:
		return CertValid
	}
}

const maxCertDomains = 100

// Domains 是证书覆盖的域名：主机名、*. 开头的一级通配符或 IP，均为小写
type Domains []string

// normalizeDomains 转小写、国际化域名转 punycode、去重并保持顺序；只接受主机名和一级通配符
func normalizeDomains(in []string) (Domains, error) {
	out := Domains{}
	for _, d := range in {
		d = strings.ToLower(strings.TrimSpace(d))
		host, wildcard := strings.CutPrefix(d, "*.")
		ascii, err := idna.Lookup.ToASCII(host)
		if err != nil || ascii == "" || !strings.Contains(ascii, ".") || strings.Contains(ascii, "*") || len(ascii) > 253 {
			return nil, ErrCertificateInvalid
		}
		if wildcard {
			ascii = "*." + ascii
		}
		if !slices.Contains(out, ascii) {
			out = append(out, ascii)
		}
	}
	if len(out) == 0 || len(out) > maxCertDomains {
		return nil, ErrCertificateInvalid
	}
	return out, nil
}

func decodeDomains(s string) (Domains, error) {
	var d Domains
	err := json.Unmarshal([]byte(s), &d)
	return d, err
}

// Covers 判断 name 是否被证书覆盖：精确匹配，或被 *.example.com 覆盖一级子域名
func (d Domains) Covers(name string) bool {
	name = strings.ToLower(name)
	for _, domain := range d {
		if domain == name {
			return true
		}
		suffix, ok := strings.CutPrefix(domain, "*.")
		if !ok {
			continue
		}
		label, rest, found := strings.Cut(name, ".")
		if found && label != "" && rest == suffix {
			return true
		}
	}
	return false
}

// issuedCert 是从证书 PEM 解析出的信息
type issuedCert struct {
	Domains   Domains
	Issuer    string
	NotBefore time.Time
	NotAfter  time.Time
	Leaf      *x509.Certificate
}

// parseIssuedCert 校验证书与私钥匹配，并从叶子证书解析域名、签发者和有效期
func parseIssuedCert(certPEM, keyPEM string) (*issuedCert, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, ErrCertificateInvalid
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, ErrCertificateInvalid
	}
	c := &issuedCert{Domains: Domains{}, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, Leaf: leaf, Issuer: leaf.Issuer.CommonName}
	if len(leaf.Issuer.Organization) > 0 {
		c.Issuer = leaf.Issuer.Organization[0]
	}
	for _, name := range leaf.DNSNames {
		if name = strings.ToLower(name); !slices.Contains(c.Domains, name) {
			c.Domains = append(c.Domains, name)
		}
	}
	for _, ip := range leaf.IPAddresses {
		if addr, ok := netip.AddrFromSlice(ip); ok {
			c.Domains = append(c.Domains, addr.Unmap().String())
		}
	}
	if len(c.Domains) == 0 {
		return nil, ErrCertificateInvalid
	}
	return c, nil
}

// apply 把证书内容、签发者和有效期写进 m。域名不在这里写：自动申请的证书保留申请时的域名，
// 上传的证书由调用方写入解析出的域名
func (c *issuedCert) apply(m *model.Certificate, certPEM, keyPEM string) {
	m.CertPEM, m.KeyPEM, m.Issuer = certPEM, keyPEM, truncateRunes(c.Issuer, nodeFieldMaxLen)
	m.NotBefore, m.NotAfter = &c.NotBefore, &c.NotAfter
	m.Revision++
}

// applyUpload 写入上传的证书，域名取证书的 SAN
func (c *issuedCert) applyUpload(m *model.Certificate, certPEM, keyPEM string) error {
	domains, err := json.Marshal(c.Domains)
	if err != nil {
		return err
	}
	c.apply(m, certPEM, keyPEM)
	m.Domains = string(domains)
	return nil
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// CertificateInput 是创建和修改证书时提交的内容，字段按来源取用
type CertificateInput struct {
	Name         string      `json:"name"`
	Source       CertSource  `json:"source"`
	Domains      []string    `json:"domains"`
	DNSAccountID uint        `json:"dns_account_id"`
	KeyType      CertKeyType `json:"key_type"`
	AutoRenew    bool        `json:"auto_renew"`
	CertPEM      string      `json:"cert_pem"`
	KeyPEM       string      `json:"key_pem"`
}

const maxPEMLen = 64 << 10

// normalize 校验与来源无关的字段和自动申请的字段；上传的 PEM 在保存时解析
func (in CertificateInput) normalize() (CertificateInput, Domains, error) {
	out := CertificateInput{Name: strings.TrimSpace(in.Name), Source: in.Source}
	if out.Name == "" || utf8.RuneCountInString(out.Name) > nodeFieldMaxLen {
		return out, nil, ErrCertificateInvalid
	}
	switch in.Source {
	case CertACME:
		domains, err := normalizeDomains(in.Domains)
		if err != nil {
			return out, nil, err
		}
		out.KeyType = in.KeyType
		if out.KeyType == "" {
			out.KeyType = KeyEC256
		}
		if _, ok := out.KeyType.lego(); !ok || in.DNSAccountID == 0 {
			return out, nil, ErrCertificateInvalid
		}
		out.DNSAccountID, out.AutoRenew = in.DNSAccountID, in.AutoRenew
		return out, domains, nil
	case CertUpload:
		out.CertPEM, out.KeyPEM = strings.TrimSpace(in.CertPEM), strings.TrimSpace(in.KeyPEM)
		if (out.CertPEM == "") != (out.KeyPEM == "") || len(out.CertPEM) > maxPEMLen || len(out.KeyPEM) > maxPEMLen {
			return out, nil, ErrCertificateInvalid
		}
		return out, nil, nil
	}
	return out, nil, ErrCertificateInvalid
}

// CertificateRecord 是返回给前端的证书，不含 PEM
type CertificateRecord struct {
	ID            uint
	Name          string
	Source        CertSource
	Domains       Domains
	DNSAccountID  uint
	KeyType       CertKeyType
	AutoRenew     bool
	Status        CertStatus
	Issuing       bool
	LastError     string
	LastAttemptAt *time.Time
	NextAttemptAt *time.Time
	Issuer        string
	NotBefore     *time.Time
	NotAfter      *time.Time
	InboundCount  int64
}

// CertIssuingState 提供证书申请任务的运行状态并能唤醒任务，由 CertWorker 实现
type CertIssuingState interface {
	Issuing(id uint) bool
	Trigger()
}

type CertificateService struct {
	db     *gorm.DB
	worker CertIssuingState
	now    func() time.Time
}

func NewCertificateService(db *gorm.DB, worker CertIssuingState, now func() time.Time) *CertificateService {
	return &CertificateService{db: db, worker: worker, now: now}
}

func (s *CertificateService) record(m *model.Certificate, inboundCount int64) (*CertificateRecord, error) {
	domains, err := decodeDomains(m.Domains)
	if err != nil {
		return nil, err
	}
	return &CertificateRecord{
		ID: m.ID, Name: m.Name, Source: CertSource(m.Source), Domains: domains,
		DNSAccountID: m.DNSAccountID, KeyType: CertKeyType(m.KeyType), AutoRenew: m.AutoRenew,
		Status: newCertStatus(m, s.now()), Issuing: s.worker.Issuing(m.ID),
		LastError: m.LastError, LastAttemptAt: m.LastAttemptAt, NextAttemptAt: m.NextAttemptAt,
		Issuer: m.Issuer, NotBefore: m.NotBefore, NotAfter: m.NotAfter, InboundCount: inboundCount,
	}, nil
}

func (s *CertificateService) List() ([]CertificateRecord, error) {
	var rows []model.Certificate
	if err := s.db.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		CertificateID uint
		Count         int64
	}
	err := s.db.Model(&model.Inbound{}).Select("certificate_id, COUNT(*) AS count").Where("certificate_id <> 0").Group("certificate_id").Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	byCert := make(map[uint]int64, len(counts))
	for _, c := range counts {
		byCert[c.CertificateID] = c.Count
	}
	records := make([]CertificateRecord, len(rows))
	for i := range rows {
		r, err := s.record(&rows[i], byCert[rows[i].ID])
		if err != nil {
			return nil, err
		}
		records[i] = *r
	}
	return records, nil
}

func (s *CertificateService) Create(in CertificateInput) (*CertificateRecord, error) {
	in, domains, err := in.normalize()
	if err != nil {
		return nil, err
	}
	row := model.Certificate{Name: in.Name, Source: string(in.Source)}
	switch in.Source {
	case CertACME:
		if err := s.applyACME(&row, in, domains); err != nil {
			return nil, err
		}
		now := s.now()
		row.NextAttemptAt = &now
	case CertUpload:
		if in.CertPEM == "" {
			return nil, ErrCertificateInvalid
		}
		parsed, err := parseIssuedCert(in.CertPEM, in.KeyPEM)
		if err != nil {
			return nil, err
		}
		if err := parsed.applyUpload(&row, in.CertPEM, in.KeyPEM); err != nil {
			return nil, err
		}
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkNameFree(tx, in.Name, 0); err != nil {
			return err
		}
		if err := s.checkDNSAccount(tx, row.DNSAccountID, in.Source); err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return nil, err
	}
	if in.Source == CertACME {
		s.worker.Trigger()
	}
	return s.record(&row, 0)
}

// applyACME 写入自动申请的字段；域名或密钥类型变化时安排立即重新申请
func (s *CertificateService) applyACME(m *model.Certificate, in CertificateInput, domains Domains) error {
	encoded, err := json.Marshal(domains)
	if err != nil {
		return err
	}
	reissue := m.ID == 0 || m.KeyType != string(in.KeyType) || m.Domains != string(encoded)
	m.Domains, m.KeyType, m.DNSAccountID = string(encoded), string(in.KeyType), in.DNSAccountID
	turnedOn := in.AutoRenew && !m.AutoRenew
	m.AutoRenew = in.AutoRenew
	now := s.now()
	switch {
	case reissue:
		m.NextAttemptAt, m.FailCount, m.LastError = &now, 0, ""
	case m.CertPEM == "":
	case !m.AutoRenew:
		m.NextAttemptAt = nil
	case turnedOn:
		at := fallbackRenewAt(*m.NotBefore, *m.NotAfter)
		m.NextAttemptAt = &at
	}
	return nil
}

// Update 修改证书，来源不能改；返回 ErrCertificateDomainsInUse 时不做任何修改
func (s *CertificateService) Update(id uint, in CertificateInput) (*CertificateRecord, error) {
	in, domains, err := in.normalize()
	if err != nil {
		return nil, err
	}
	var row model.Certificate
	var inboundCount int64
	trigger := false
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if CertSource(row.Source) != in.Source {
			return ErrCertificateInvalid
		}
		if err := s.checkNameFree(tx, in.Name, id); err != nil {
			return err
		}
		row.Name = in.Name
		switch in.Source {
		case CertACME:
			if err := s.checkDNSAccount(tx, in.DNSAccountID, in.Source); err != nil {
				return err
			}
			if err := s.applyACME(&row, in, domains); err != nil {
				return err
			}
			trigger = row.NextAttemptAt != nil && !row.NextAttemptAt.After(s.now())
		case CertUpload:
			if in.CertPEM != "" {
				parsed, err := parseIssuedCert(in.CertPEM, in.KeyPEM)
				if err != nil {
					return err
				}
				if err := parsed.applyUpload(&row, in.CertPEM, in.KeyPEM); err != nil {
					return err
				}
			}
		}
		newDomains, err := decodeDomains(row.Domains)
		if err != nil {
			return err
		}
		if err := s.checkInboundsCovered(tx, id, newDomains); err != nil {
			return err
		}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Model(&model.Inbound{}).Where("certificate_id = ?", id).Count(&inboundCount).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCertificateNotFound
	}
	if err != nil {
		return nil, err
	}
	if trigger {
		s.worker.Trigger()
	}
	return s.record(&row, inboundCount)
}

// Renew 安排立即申请或续期，仅自动申请的证书
func (s *CertificateService) Renew(id uint) (*CertificateRecord, error) {
	if s.worker.Issuing(id) {
		return nil, ErrCertificateBusy
	}
	var row model.Certificate
	var inboundCount int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if CertSource(row.Source) != CertACME {
			return ErrCertificateInvalid
		}
		now := s.now()
		row.NextAttemptAt = &now
		if err := tx.Model(&row).Update("next_attempt_at", now).Error; err != nil {
			return err
		}
		return tx.Model(&model.Inbound{}).Where("certificate_id = ?", id).Count(&inboundCount).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCertificateNotFound
	}
	if err != nil {
		return nil, err
	}
	s.worker.Trigger()
	return s.record(&row, inboundCount)
}

func (s *CertificateService) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Inbound{}).Where("certificate_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		var settings Settings
		if err := settings.load(tx); err != nil {
			return err
		}
		if count > 0 || settings.CertificateID == id {
			return ErrCertificateInUse
		}
		res := tx.Delete(&model.Certificate{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrCertificateNotFound
		}
		return nil
	})
}

func (s *CertificateService) checkNameFree(tx *gorm.DB, name string, exceptID uint) error {
	var count int64
	if err := tx.Model(&model.Certificate{}).Where(&model.Certificate{Name: name}).Where("id <> ?", exceptID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrCertificateNameExists
	}
	return nil
}

func (s *CertificateService) checkDNSAccount(tx *gorm.DB, id uint, source CertSource) error {
	if source != CertACME {
		return nil
	}
	var count int64
	if err := tx.Model(&model.DNSAccount{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrCertificateInvalid
	}
	return nil
}

// checkInboundsCovered 检查引用该证书的入站的 server_name 仍被 domains 覆盖
func (s *CertificateService) checkInboundsCovered(tx *gorm.DB, certID uint, domains Domains) error {
	var inbounds []model.Inbound
	if err := tx.Select("id", "security").Where("certificate_id = ?", certID).Find(&inbounds).Error; err != nil {
		return err
	}
	for _, in := range inbounds {
		var sec proxy.Security
		if err := json.Unmarshal([]byte(in.Security), &sec); err != nil {
			return err
		}
		if sec.TLS != nil && !domains.Covers(sec.TLS.ServerName) {
			return ErrCertificateDomainsInUse
		}
	}
	return nil
}

// fallbackRenewAt 是 CA 不提供 ARI 时的续期时间：剩余有效期不足总有效期的 1/3 时
func fallbackRenewAt(notBefore, notAfter time.Time) time.Time {
	return notAfter.Add(-notAfter.Sub(notBefore) / 3)
}
