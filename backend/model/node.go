package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type Node struct {
	ID      uint   `gorm:"primaryKey"`
	Name    string `gorm:"size:255;uniqueIndex;not null"`
	Address string `gorm:"size:255;not null"`
	Token   string `gorm:"size:64;uniqueIndex;not null"`
	Remark  string `gorm:"size:255;not null;default:''"`
	// 节点应运行的 Xray 内核版本，空串表示没有指定，节点保持现有的内核
	XrayVersion string `gorm:"size:64;not null;default:''"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewToken 生成新令牌，写入 Token 并返回
func (n *Node) NewToken() string {
	n.Token = randomToken()
	return n.Token
}

// randomToken 返回 32 字节随机数的 hex
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read 不会返回错误
	return hex.EncodeToString(b)
}
