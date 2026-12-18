package model

import "time"

// DNSAccount 是 DNS 服务商的 API 凭据，自动申请证书时用来添加验证记录
type DNSAccount struct {
	ID       uint   `gorm:"primaryKey"`
	Name     string `gorm:"size:255;not null;uniqueIndex"`
	Provider string `gorm:"size:32;not null"`
	// JSON 对象，键为服务商定义的字段键
	Credentials string `gorm:"type:text;not null"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Certificate 是一张 TLS 证书及其私钥，来源为自动申请（acme）或上传（upload）
type Certificate struct {
	ID     uint   `gorm:"primaryKey"`
	Name   string `gorm:"size:255;not null;uniqueIndex"`
	Source string `gorm:"size:16;not null"`
	// 证书覆盖的域名，JSON 数组：自动申请时为申请的域名，上传时从证书的 SAN 解析
	Domains string `gorm:"type:text;not null"`

	DNSAccountID uint   `gorm:"not null;default:0;index"`
	KeyType      string `gorm:"size:16;not null;default:''"`
	// 不设数据库默认值：GORM 创建时会把 false 当作零值改用默认值
	AutoRenew bool `gorm:"not null"`
	// 下次尝试申请或续期的时间，为空表示不安排
	NextAttemptAt *time.Time `gorm:"index"`
	LastAttemptAt *time.Time
	// 最近一次申请失败的原因和连续失败次数，成功后清空
	LastError string `gorm:"type:text;not null"`
	FailCount uint   `gorm:"not null;default:0"`

	// 当前证书（含中间证书链）和私钥；自动申请的证书在首次签发前为空
	CertPEM   string `gorm:"type:text;not null"`
	KeyPEM    string `gorm:"type:text;not null"`
	Issuer    string `gorm:"size:255;not null;default:''"`
	NotBefore *time.Time
	NotAfter  *time.Time
	// 证书内容的版本，每次签发、续期或替换后加一
	Revision uint `gorm:"not null;default:0"`

	CreatedAt time.Time
	UpdatedAt time.Time
}
