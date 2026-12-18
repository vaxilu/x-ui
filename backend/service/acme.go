package service

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/registration"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

const acmeAccountKey = "acme_account"

// IssueRequest 是一次证书申请；Replaces 为续期时被替换的旧证书，首次申请为 nil
type IssueRequest struct {
	Domains     Domains
	KeyType     CertKeyType
	Provider    DNSProviderID
	Credentials map[string]string
	Replaces    *x509.Certificate
}

// IssuedPEM 是签发结果：证书含中间证书链
type IssuedPEM struct {
	CertPEM string
	KeyPEM  string
}

// acmeAccount 是存在 settings 表中的 ACME 账号，目录地址变化后需要重新注册
type acmeAccount struct {
	Directory string `json:"directory"`
	KeyPEM    string `json:"key_pem"`
	URI       string `json:"uri"`
}

// acmeUser 实现 lego 的 registration.User；账号不带邮箱
type acmeUser struct {
	key crypto.PrivateKey
	reg *registration.Resource
}

func (u *acmeUser) GetEmail() string                        { return "" }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.reg }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

// ACMEIssuer 用 lego 向 CA 申请证书，域名验证只用 DNS-01
type ACMEIssuer struct {
	db         *gorm.DB
	directory  string
	httpClient *http.Client
	// dnsOptions 和 newProvider 在测试里替换成本地 DNS 和测试服务商
	dnsOptions  []dns01.ChallengeOption
	newProvider func(DNSProviderID, map[string]string) (challenge.Provider, error)
	// 串行化账号的读取和注册，避免并发时重复注册
	mu sync.Mutex
}

func NewACMEIssuer(db *gorm.DB, directory string) *ACMEIssuer {
	return &ACMEIssuer{
		db: db, directory: directory,
		httpClient:  &http.Client{Timeout: 2 * time.Minute},
		newProvider: DNSProviderID.challengeProvider,
	}
}

// client 返回已注册账号的 lego 客户端；账号不存在或目录地址变化时注册新账号
func (a *ACMEIssuer) client() (*lego.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var setting model.Setting
	err := a.db.Where(&model.Setting{Key: acmeAccountKey}).First(&setting).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var account acmeAccount
	if err == nil {
		if err := json.Unmarshal([]byte(setting.Value), &account); err != nil {
			return nil, err
		}
	}
	if account.Directory == a.directory && account.URI != "" {
		key, err := certcrypto.ParsePEMPrivateKey([]byte(account.KeyPEM))
		if err != nil {
			return nil, err
		}
		return a.newClient(&acmeUser{key: key, reg: &registration.Resource{URI: account.URI}})
	}
	return a.register()
}

func (a *ACMEIssuer) register() (*lego.Client, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	user := &acmeUser{key: key}
	client, err := a.newClient(user)
	if err != nil {
		return nil, err
	}
	reg, err := client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
	if err != nil {
		return nil, fmt.Errorf("注册 ACME 账号: %w", err)
	}
	user.reg = reg
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	value, err := json.Marshal(acmeAccount{
		Directory: a.directory,
		KeyPEM:    string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})),
		URI:       reg.URI,
	})
	if err != nil {
		return nil, err
	}
	setting := model.Setting{Key: acmeAccountKey, Value: string(value)}
	if err := a.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&setting).Error; err != nil {
		return nil, err
	}
	return client, nil
}

func (a *ACMEIssuer) newClient(user *acmeUser) (*lego.Client, error) {
	cfg := lego.NewConfig(user)
	cfg.CADirURL = a.directory
	cfg.HTTPClient = a.httpClient
	cfg.UserAgent = "x-ui"
	return lego.NewClient(cfg)
}

// Issue 申请一张覆盖 req.Domains 的证书，私钥每次重新生成
func (a *ACMEIssuer) Issue(req IssueRequest) (IssuedPEM, error) {
	keyType, ok := req.KeyType.lego()
	if !ok {
		return IssuedPEM{}, fmt.Errorf("未知的密钥类型: %q", req.KeyType)
	}
	client, err := a.client()
	if err != nil {
		return IssuedPEM{}, err
	}
	provider, err := a.newProvider(req.Provider, req.Credentials)
	if err != nil {
		return IssuedPEM{}, err
	}
	if err := client.Challenge.SetDNS01Provider(provider, a.dnsOptions...); err != nil {
		return IssuedPEM{}, err
	}
	key, err := certcrypto.GeneratePrivateKey(keyType)
	if err != nil {
		return IssuedPEM{}, err
	}
	obtain := certificate.ObtainRequest{Domains: req.Domains, PrivateKey: key, Bundle: true}
	if req.Replaces != nil {
		// 带上被替换证书的 ARI ID，CA 据此关联续期；生成失败不影响申请
		obtain.ReplacesCertID, _ = certificate.MakeARICertID(req.Replaces)
	}
	res, err := client.Certificate.Obtain(obtain)
	if err != nil {
		return IssuedPEM{}, err
	}
	return IssuedPEM{CertPEM: string(res.Certificate), KeyPEM: string(res.PrivateKey)}, nil
}

// RenewAt 返回 CA 通过 ARI 建议的续期时间；CA 不支持 ARI 时返回错误
func (a *ACMEIssuer) RenewAt(leaf *x509.Certificate, now time.Time) (time.Time, error) {
	client, err := a.client()
	if err != nil {
		return time.Time{}, err
	}
	info, err := client.Certificate.GetRenewalInfo(certificate.RenewalInfoRequest{Cert: leaf})
	if err != nil {
		return time.Time{}, err
	}
	if at := info.ShouldRenewAt(now, info.SuggestedWindow.End.Sub(now)); at != nil {
		return *at, nil
	}
	return info.SuggestedWindow.End, nil
}
