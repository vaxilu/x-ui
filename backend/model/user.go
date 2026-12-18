package model

import "time"

// Role 是用户的类型，决定能否登录后台；新增取值后需在下面每个方法里补齐
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleUser:
		return true
	default:
		return false
	}
}

func (r Role) CanLogin() bool {
	switch r {
	case RoleAdmin:
		return true
	case RoleUser:
		return false
	default:
		// 库里出现未知角色（如高版本写入后降级）时不允许登录
		return false
	}
}

// UserStatus 由用户和套餐在读取时计算，不入库
type UserStatus string

const (
	UserDisabled  UserStatus = "disabled"
	UserNoPlan    UserStatus = "no_plan"
	UserExpired   UserStatus = "expired"
	UserExhausted UserStatus = "exhausted"
	UserActive    UserStatus = "active"
)

func (s UserStatus) Valid() bool {
	switch s {
	case UserDisabled, UserNoPlan, UserExpired, UserExhausted, UserActive:
		return true
	default:
		return false
	}
}

type User struct {
	ID       uint   `gorm:"primaryKey"`
	Username string `gorm:"size:64;uniqueIndex;not null"`
	// 空表示不能用密码登录；不能登录的角色始终为空
	PasswordHash string `gorm:"size:255;not null;default:''"`
	Role         Role   `gorm:"size:16;not null;default:'user'"`
	Remark       string `gorm:"size:255;not null;default:''"`
	// 旧库加列时需要默认值；false 本身就是零值，默认值不会覆盖显式写入的 false
	Enabled bool `gorm:"not null;default:false"`
	// 旧库加列时为空串，由 UserService.EnsureAdmin 补齐
	UUID string `gorm:"size:36;uniqueIndex;not null;default:''"`
	// 订阅地址中的令牌。加列后已有用户同为空串，所以不用唯一索引；由 UserService.EnsureAdmin 补齐
	SubToken string `gorm:"size:64;not null;default:'';index"`
	// 0 表示没有套餐
	PlanID      uint  `gorm:"not null;default:0;index"`
	TrafficUp   int64 `gorm:"not null;default:0"`
	TrafficDown int64 `gorm:"not null;default:0"`
	// 下次自动清零流量的时间，UTC；nil 表示不自动清零
	TrafficResetAt *time.Time `gorm:"index"`
	// nil 表示不限，UTC
	ExpireAt  *time.Time `gorm:"index"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewSubToken 生成新的订阅令牌，写入 SubToken 并返回
func (u *User) NewSubToken() string {
	u.SubToken = randomToken()
	return u.SubToken
}

// ScheduleTrafficReset 重新计算 TrafficResetAt，plan 为用户所属套餐，无套餐时传 nil。
// 原来的时间已到但还没清零、且仍需清零时保持原值，否则会漏掉这一次
func (u *User) ScheduleTrafficReset(plan *Plan, now time.Time, loc *time.Location) {
	anchor := u.CreatedAt
	if u.ExpireAt != nil {
		anchor = *u.ExpireAt
	}
	var next *time.Time
	if plan != nil {
		next = plan.TrafficReset.next(anchor, now, loc)
	}
	if next != nil && u.TrafficResetAt != nil && !u.TrafficResetAt.After(now) {
		return
	}
	u.TrafficResetAt = next
}

// Status 按禁用、无套餐、到期、流量用完的顺序判断，plan 为用户所属套餐，无套餐时传 nil
func (u *User) Status(plan *Plan, now time.Time) UserStatus {
	switch {
	case !u.Enabled:
		return UserDisabled
	case u.PlanID == 0 || plan == nil:
		return UserNoPlan
	case u.ExpireAt != nil && !now.Before(*u.ExpireAt):
		return UserExpired
	case plan.TrafficLimit > 0 && u.TrafficUp+u.TrafficDown >= plan.TrafficLimit:
		return UserExhausted
	default:
		return UserActive
	}
}
