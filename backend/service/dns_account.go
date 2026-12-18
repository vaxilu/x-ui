package service

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"x-ui/backend/model"
)

var (
	ErrDNSAccountNotFound   = errors.New("DNS 账号不存在")
	ErrDNSAccountNameExists = errors.New("名称已存在")
	ErrDNSAccountInvalid    = errors.New("名称和服务商的必填字段不能为空，名称最长 255 个字符")
	ErrDNSAccountInUse      = errors.New("DNS 账号正在被证书使用")
)

const dnsCredentialMaxLen = 4096

// DNSAccountInput 是创建和修改 DNS 账号时提交的内容；修改时敏感字段为空表示保持原值
type DNSAccountInput struct {
	Name        string            `json:"name"`
	Provider    DNSProviderID     `json:"provider"`
	Credentials map[string]string `json:"credentials"`
}

// normalize 去空白、只保留服务商定义的字段；old 为修改前的凭据，新建时为 nil
func (in DNSAccountInput) normalize(old map[string]string) (DNSAccountInput, error) {
	out := DNSAccountInput{Name: strings.TrimSpace(in.Name), Provider: in.Provider, Credentials: map[string]string{}}
	def, ok := in.Provider.definition()
	if !ok || out.Name == "" || utf8.RuneCountInString(out.Name) > nodeFieldMaxLen {
		return out, ErrDNSAccountInvalid
	}
	for _, f := range def.Fields {
		v := strings.TrimSpace(in.Credentials[f.Key])
		if v == "" && f.Secret {
			v = old[f.Key]
		}
		if (f.Required && v == "") || len(v) > dnsCredentialMaxLen {
			return out, ErrDNSAccountInvalid
		}
		if v != "" {
			out.Credentials[f.Key] = v
		}
	}
	return out, nil
}

// DNSAccountRecord 是返回给前端的 DNS 账号：敏感字段的值置空，Configured 列出已填写的敏感字段
type DNSAccountRecord struct {
	ID               uint
	Name             string
	Provider         DNSProviderID
	Credentials      map[string]string
	Configured       []string
	CertificateCount int64
}

func newDNSAccountRecord(m *model.DNSAccount, certCount int64) (*DNSAccountRecord, error) {
	creds, err := decodeCredentials(m.Credentials)
	if err != nil {
		return nil, err
	}
	r := &DNSAccountRecord{ID: m.ID, Name: m.Name, Provider: DNSProviderID(m.Provider), Credentials: map[string]string{}, Configured: []string{}, CertificateCount: certCount}
	def, _ := r.Provider.definition()
	for _, f := range def.Fields {
		v := creds[f.Key]
		if f.Secret {
			if v != "" {
				r.Configured = append(r.Configured, f.Key)
			}
			v = ""
		}
		r.Credentials[f.Key] = v
	}
	return r, nil
}

func decodeCredentials(s string) (map[string]string, error) {
	creds := map[string]string{}
	if err := json.Unmarshal([]byte(s), &creds); err != nil {
		return nil, err
	}
	return creds, nil
}

type DNSAccountService struct {
	db *gorm.DB
}

func NewDNSAccountService(db *gorm.DB) *DNSAccountService {
	return &DNSAccountService{db: db}
}

func (s *DNSAccountService) List() ([]DNSAccountRecord, error) {
	var rows []model.DNSAccount
	if err := s.db.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		DNSAccountID uint
		Count        int64
	}
	err := s.db.Model(&model.Certificate{}).Select("dns_account_id, COUNT(*) AS count").Where("dns_account_id <> 0").Group("dns_account_id").Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	byAccount := make(map[uint]int64, len(counts))
	for _, c := range counts {
		byAccount[c.DNSAccountID] = c.Count
	}
	records := make([]DNSAccountRecord, len(rows))
	for i := range rows {
		r, err := newDNSAccountRecord(&rows[i], byAccount[rows[i].ID])
		if err != nil {
			return nil, err
		}
		records[i] = *r
	}
	return records, nil
}

func (s *DNSAccountService) Create(in DNSAccountInput) (*DNSAccountRecord, error) {
	in, err := in.normalize(nil)
	if err != nil {
		return nil, err
	}
	creds, err := json.Marshal(in.Credentials)
	if err != nil {
		return nil, err
	}
	row := model.DNSAccount{Name: in.Name, Provider: string(in.Provider), Credentials: string(creds)}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkNameFree(tx, in.Name, 0); err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return nil, err
	}
	return newDNSAccountRecord(&row, 0)
}

// Update 修改名称和凭据，服务商不能改
func (s *DNSAccountService) Update(id uint, in DNSAccountInput) (*DNSAccountRecord, error) {
	var row model.DNSAccount
	var certCount int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if in.Provider != DNSProviderID(row.Provider) {
			return ErrDNSAccountInvalid
		}
		old, err := decodeCredentials(row.Credentials)
		if err != nil {
			return err
		}
		if in, err = in.normalize(old); err != nil {
			return err
		}
		if err := s.checkNameFree(tx, in.Name, id); err != nil {
			return err
		}
		creds, err := json.Marshal(in.Credentials)
		if err != nil {
			return err
		}
		row.Name, row.Credentials = in.Name, string(creds)
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Model(&model.Certificate{}).Where("dns_account_id = ?", id).Count(&certCount).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDNSAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return newDNSAccountRecord(&row, certCount)
}

func (s *DNSAccountService) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Certificate{}).Where("dns_account_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrDNSAccountInUse
		}
		res := tx.Delete(&model.DNSAccount{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrDNSAccountNotFound
		}
		return nil
	})
}

func (s *DNSAccountService) checkNameFree(tx *gorm.DB, name string, exceptID uint) error {
	var count int64
	if err := tx.Model(&model.DNSAccount{}).Where(&model.DNSAccount{Name: name}).Where("id <> ?", exceptID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrDNSAccountNameExists
	}
	return nil
}
