package service

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

const (
	jwtSecretKey = "jwt_secret"
	timezoneKey  = "timezone"

	defaultTimezone = "UTC"
	timezoneMaxLen  = 64
)

var ErrSettingInvalid = errors.New("时区应为 IANA 时区名称，如 Asia/Shanghai")

// Settings 是管理员可以修改的设置，不含 JWT 密钥
type Settings struct {
	Timezone string `json:"timezone"`
}

// load 从数据库读取，没有保存过的项取默认值
func (s *Settings) load(tx *gorm.DB) error {
	var rows []model.Setting
	if err := tx.Where(&model.Setting{Key: timezoneKey}).Find(&rows).Error; err != nil {
		return err
	}
	s.Timezone = defaultTimezone
	if len(rows) > 0 {
		s.Timezone = rows[0].Value
	}
	return nil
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
	db  *gorm.DB
	now func() time.Time
}

func NewSettingService(db *gorm.DB, now func() time.Time) *SettingService {
	return &SettingService{db: db, now: now}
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
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var old Settings
		if err := old.load(tx); err != nil || old == in {
			return err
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
	return in, err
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
