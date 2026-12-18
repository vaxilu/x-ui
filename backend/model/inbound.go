package model

import "time"

// Inbound 是节点上的一个入站；Transport、Security、Settings 为 JSON，结构见 x-ui/proxy
type Inbound struct {
	ID     uint   `gorm:"primaryKey"`
	NodeID uint   `gorm:"not null;uniqueIndex:idx_inbound_node_port"`
	Port   uint16 `gorm:"not null;uniqueIndex:idx_inbound_node_port"`
	Listen string `gorm:"size:64;not null;default:''"`
	Remark string `gorm:"size:255;not null;default:''"`
	// 不设数据库默认值：GORM 创建时会把 false 当作零值改用默认值
	Enabled   bool   `gorm:"not null"`
	Protocol  string `gorm:"size:32;not null"`
	Core      string `gorm:"size:32;not null"`
	Transport string `gorm:"type:text;not null"`
	Security  string `gorm:"type:text;not null"`
	Settings  string `gorm:"type:text;not null"`
	// 安全层为 TLS 时引用的证书，与 Security 中的 certificate_id 一致，便于按证书查询；否则为 0
	CertificateID uint `gorm:"not null;default:0;index"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
