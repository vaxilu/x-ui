package service

import (
	"crypto/rand"
	"encoding/base64"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

const jwtSecretKey = "jwt_secret"

type SettingService struct {
	db *gorm.DB
}

func NewSettingService(db *gorm.DB) *SettingService {
	return &SettingService{db: db}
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
