package service

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

const (
	subscriptionNameKey = "subscription_name"
	jwtSecretKey        = "jwt_secret"
	timezoneKey         = "timezone"
	// 面板 HTTPS 使用的证书 ID，没有这一行表示不启用
	webCertificateKey = "web_certificate_id"

	defaultTimezone = "UTC"
	timezoneMaxLen  = 64
)

var (
	ErrSubscriptionNameInvalid = errors.New("订阅名称最多 128 个字符，不能包含控制字符、斜杠或反斜杠")
	ErrSettingInvalid          = errors.New("时区应为 IANA 时区名称，如 Asia/Shanghai")
	ErrSettingCertificate      = errors.New("证书不存在或还没有签发")
)

type SubscriptionName string

func (n SubscriptionName) normalize() (string, error) {
	name := strings.TrimSpace(string(n))
	if utf8.RuneCountInString(name) > 128 || strings.ContainsAny(string(n), "/\\\u2028\u2029") || strings.IndexFunc(string(n), unicode.IsControl) >= 0 {
		return "", ErrSubscriptionNameInvalid
	}
	return name, nil
}

// Settings 是管理员可以修改的设置，不含 JWT 密钥
type Settings struct {
	Timezone string `json:"timezone"`
	// 面板 HTTPS 使用的证书，0 表示不启用
	CertificateID    uint    `json:"certificate_id"`
	SubscriptionName *string `json:"subscription_name"`
}

// load 从数据库读取，没有保存过的项取默认值
func (s *Settings) load(tx *gorm.DB) error {
	var rows []model.Setting
	keys := clause.IN{Column: clause.Column{Name: "key"}, Values: []any{timezoneKey, webCertificateKey, subscriptionNameKey}}
	if err := tx.Where(keys).Find(&rows).Error; err != nil {
		return err
	}
	*s = Settings{Timezone: defaultTimezone, SubscriptionName: new(string)}
	for _, row := range rows {
		switch row.Key {
		case subscriptionNameKey:
			s.SubscriptionName = &row.Value
		case timezoneKey:
			s.Timezone = row.Value
		case webCertificateKey:
			id, err := strconv.ParseUint(row.Value, 10, 0)
			if err != nil {
				return err
			}
			s.CertificateID = uint(id)
		}
	}
	return nil
}

// saveCertificate 保存 HTTPS 证书的选择，只接受已经签发的证书
func (s *Settings) saveCertificate(tx *gorm.DB) error {
	row := model.Setting{Key: webCertificateKey}
	if s.CertificateID == 0 {
		return tx.Delete(&row).Error
	}
	var count int64
	if err := tx.Model(&model.Certificate{}).Where("id = ? AND cert_pem <> ?", s.CertificateID, "").Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrSettingCertificate
	}
	row.Value = strconv.FormatUint(uint64(s.CertificateID), 10)
	return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
}

func (s *Settings) location() (*time.Location, error) {
	// LoadLocation 把空串当作 UTC、把 Local 当作服务器时区，都不是明确的时区名称
	if s.Timezone == "" || s.Timezone == "Local" || len(s.Timezone) > timezoneMaxLen {
		return nil, ErrSettingInvalid
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil, ErrSettingInvalid
	}
	return loc, nil
}

type SettingService struct {
	db   *gorm.DB
	cert *WebCertificate
	now  func() time.Time
}

func NewSettingService(db *gorm.DB, cert *WebCertificate, now func() time.Time) *SettingService {
	return &SettingService{db: db, cert: cert, now: now}
}

func (s *SettingService) Get() (Settings, error) {
	var settings Settings
	err := settings.load(s.db)
	return settings, err
}

// Update 保存设置；时区变化时重新计算所有用户下次清零流量的时间
func (s *SettingService) Update(in Settings) (Settings, error) {
	loc, err := in.location()
	if err != nil {
		return Settings{}, err
	}
	if in.SubscriptionName != nil {
		name, err := SubscriptionName(*in.SubscriptionName).normalize()
		if err != nil {
			return Settings{}, err
		}
		in.SubscriptionName = &name
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var old Settings
		if err := old.load(tx); err != nil {
			return err
		}
		if old.CertificateID != in.CertificateID {
			if err := in.saveCertificate(tx); err != nil {
				return err
			}
		}
		if in.SubscriptionName == nil {
			in.SubscriptionName = old.SubscriptionName
		} else if *in.SubscriptionName != *old.SubscriptionName {
			row := model.Setting{Key: subscriptionNameKey, Value: *in.SubscriptionName}
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		if old.Timezone == in.Timezone {
			return nil
		}
		row := model.Setting{Key: timezoneKey, Value: in.Timezone}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return err
		}
		var plans []model.Plan
		if err := tx.Where("traffic_reset <> ?", model.ResetNever).Find(&plans).Error; err != nil {
			return err
		}
		schedule := trafficSchedule{now: s.now(), loc: loc}
		for i := range plans {
			if err := schedule.replan(tx, &plans[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Settings{}, err
	}
	s.cert.Invalidate()
	return in, nil
}

// DisableHTTPS 关闭面板的 HTTPS，正在运行的面板在 webCertificateTTL 内生效
func (s *SettingService) DisableHTTPS() error {
	return (&Settings{}).saveCertificate(s.db)
}

// JWTSecret 返回 JWT 的签名密钥：库里没有时写入一个随机值，已有则保留原值
func (s *SettingService) JWTSecret() ([]byte, error) {
	secret := make([]byte, 32)
	rand.Read(secret)
	setting := model.Setting{Key: jwtSecretKey, Value: base64.StdEncoding.EncodeToString(secret)}
	if err := s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&setting).Error; err != nil {
		return nil, err
	}
	if err := s.db.Where(&model.Setting{Key: jwtSecretKey}).First(&setting).Error; err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(setting.Value)
}
