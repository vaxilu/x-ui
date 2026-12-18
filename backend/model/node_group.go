package model

import "time"

type NodeGroup struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:255;uniqueIndex;not null"`
	Remark    string `gorm:"size:255;not null;default:''"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NodeGroupMember 表示一个节点属于一个分组；联合主键兼做按节点查询的索引
type NodeGroupMember struct {
	NodeID  uint `gorm:"primaryKey"`
	GroupID uint `gorm:"primaryKey;index"`
}
