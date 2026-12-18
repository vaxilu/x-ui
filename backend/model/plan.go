package model

import "time"

type Plan struct {
	ID     uint   `gorm:"primaryKey"`
	Name   string `gorm:"size:255;uniqueIndex;not null"`
	Remark string `gorm:"size:255;not null;default:''"`
	// 每个用户的总流量，字节，0 表示不限
	TrafficLimit int64 `gorm:"not null;default:0"`
	// Mbps，0 表示不限
	SpeedLimit uint `gorm:"not null;default:0"`
	// 同时在线的来源 IP 数，0 表示不限
	DeviceLimit uint `gorm:"not null;default:0"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// PlanGroup 表示套餐包含一个节点分组；联合主键兼做按套餐查询的索引
type PlanGroup struct {
	PlanID  uint `gorm:"primaryKey"`
	GroupID uint `gorm:"primaryKey;index"`
}
