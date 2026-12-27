package model

import "time"

// TrafficReset 是自动清零已用流量的方式
type TrafficReset string

const (
	ResetNever TrafficReset = "never"
	// ResetMonthStart 在每月 1 日 0 点清零
	ResetMonthStart TrafficReset = "month_start"
	// ResetUserDay 在每月与用户到期时间相同的日期和时刻清零，没有到期时间时取创建时间
	ResetUserDay TrafficReset = "user_day"
)

func (r TrafficReset) Valid() bool {
	switch r {
	case ResetNever, ResetMonthStart, ResetUserDay:
		return true
	default:
		return false
	}
}

// next 返回 now 之后的第一个清零时间（UTC），不清零时返回 nil。日期按 loc 计算
func (r TrafficReset) next(anchor, now time.Time, loc *time.Location) *time.Time {
	day, hour, minute, second := 1, 0, 0, 0
	switch r {
	case ResetNever:
		return nil
	case ResetMonthStart:
	case ResetUserDay:
		anchor = anchor.In(loc)
		day = anchor.Day()
		hour, minute, second = anchor.Clock()
	default:
		panic("未知的流量重置方式: " + string(r))
	}
	year, month, _ := now.In(loc).Date()
	for ; ; month++ {
		// 目标月份没有这一天时取最后一天；下个月的第 0 天就是本月最后一天
		last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
		if t := time.Date(year, month, min(day, last), hour, minute, second, 0, loc).UTC(); t.After(now) {
			return &t
		}
	}
}

type Plan struct {
	ID               uint   `gorm:"primaryKey"`
	Name             string `gorm:"size:255;uniqueIndex;not null"`
	SubscriptionName string `gorm:"size:128;not null;default:''"`
	Remark           string `gorm:"size:255;not null;default:''"`
	// 每个用户的总流量，字节，0 表示不限
	TrafficLimit int64        `gorm:"not null;default:0"`
	TrafficReset TrafficReset `gorm:"size:16;not null;default:'never'"`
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
