package service

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

var (
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	ErrUserNotFound       = errors.New("用户不存在")
	ErrUsernameExists     = errors.New("用户名已存在")
	ErrUserInvalid        = errors.New("用户名不能为空且最长 64 个字符，备注最长 255 个字符")
	ErrRoleInvalid        = errors.New("角色不存在")
	ErrPasswordInvalid    = errors.New("密码长度为 8～72 个字符")
	ErrUserPlanMissing    = errors.New("套餐不存在")
	ErrUserNotAdmin       = errors.New("该用户不是管理员")
	ErrNoAdmin            = errors.New("还没有管理员账号，请先启动一次面板")
	// ErrUserProtected 表示操作会让当前登录的管理员删除、禁用自己或失去后台权限；
	// 操作者自己总是管理员，所以这条规则也保证了系统中至少有一个管理员
	ErrUserProtected = errors.New("不能删除、禁用当前账号或取消其管理员身份")
)

const (
	usernameMaxLen = 64
	passwordMinLen = 8
	// bcrypt 只处理前 72 字节
	passwordMaxBytes = 72
)

// UserInput 是创建和修改用户时可填写的字段
type UserInput struct {
	Username string     `json:"username"`
	Remark   string     `json:"remark"`
	Role     model.Role `json:"role"`
	// 角色能登录时，创建必填，修改时空串表示不改；角色不能登录时忽略
	Password string     `json:"password"`
	Enabled  bool       `json:"enabled"`
	PlanID   uint       `json:"plan_id"`
	ExpireAt *time.Time `json:"expire_at"`
}

func (in UserInput) normalize() (UserInput, error) {
	out := in
	out.Username, out.Remark = strings.TrimSpace(in.Username), strings.TrimSpace(in.Remark)
	if out.Username == "" || utf8.RuneCountInString(out.Username) > usernameMaxLen || utf8.RuneCountInString(out.Remark) > nodeFieldMaxLen {
		return out, ErrUserInvalid
	}
	if !out.Role.Valid() {
		return out, ErrRoleInvalid
	}
	if !out.Role.CanLogin() {
		out.Password = ""
	}
	if out.Password != "" && !validPassword(out.Password) {
		return out, ErrPasswordInvalid
	}
	if out.ExpireAt != nil {
		t := out.ExpireAt.UTC()
		out.ExpireAt = &t
	}
	return out, nil
}

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= passwordMinLen && len(password) <= passwordMaxBytes
}

// hashPassword 返回新密码的哈希，没有填写新密码时返回空串
func (in UserInput) hashPassword() (string, error) {
	if in.Password == "" {
		return "", nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	return string(hash), err
}

// UserQuery 是用户列表的分页和筛选条件，零值字段不参与筛选
type UserQuery struct {
	Page   int
	Size   int
	Q      string
	Status model.UserStatus
	Role   model.Role
	// nil 表示不按套餐筛选，指向 0 表示无套餐
	PlanID *uint
}

// UserRecord 是用户及其所属套餐（无套餐时为 nil）和当前状态
type UserRecord struct {
	model.User
	Plan   *model.Plan
	Status model.UserStatus
}

type UserService struct {
	db  *gorm.DB
	now func() time.Time
	// 用户不存在时也做一次 bcrypt 比对，使响应耗时与密码错误时一致
	dummyHash []byte
}

func NewUserService(db *gorm.DB, now func() time.Time) (*UserService, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &UserService{db: db, now: now, dummyHash: hash}, nil
}

// Login 只接受能登录后台的角色，其他情况都按用户名或密码错误处理，不暴露用户是否存在
func (s *UserService) Login(username, password string) (*model.User, error) {
	var user model.User
	err := s.db.Where(&model.User{Username: username}).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err != nil || !s.canLogin(&user) {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return nil, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return &user, nil
}

// GetLoginUser 返回仍然能登录后台的用户；用户已删除或已失去登录权限时返回 ErrUserNotFound
func (s *UserService) GetLoginUser(id uint) (*model.User, error) {
	var user model.User
	err := s.db.First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !s.canLogin(&user) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *UserService) canLogin(user *model.User) bool {
	return user.Role.CanLogin() && user.PasswordHash != ""
}

// EnsureAdmin 补齐旧库中管理员的角色和凭据、所有用户缺少的订阅令牌，并在没有任何用户时创建 admin 账号，
// 返回生成的明文密码；已有用户时返回空串
func (s *UserService) EnsureAdmin() (string, error) {
	if err := s.upgradeLegacy(); err != nil {
		return "", fmt.Errorf("升级旧的管理员账号: %w", err)
	}
	if err := s.fillSubTokens(); err != nil {
		return "", fmt.Errorf("生成订阅令牌: %w", err)
	}
	var count int64
	if err := s.db.Model(&model.User{}).Count(&count).Error; err != nil {
		return "", err
	}
	if count > 0 {
		return "", nil
	}
	password := rand.Text()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	admin := model.User{Username: "admin", PasswordHash: string(hash), Role: model.RoleAdmin, Enabled: true, UUID: uuid.NewString()}
	admin.NewSubToken()
	if err := s.db.Create(&admin).Error; err != nil {
		return "", fmt.Errorf("创建 admin 账号: %w", err)
	}
	return password, nil
}

// AmbiguousAdminError 表示有多个管理员，需要指定其中一个
type AmbiguousAdminError struct {
	Usernames []string
}

func (e *AmbiguousAdminError) Error() string {
	return "有多个管理员，请指定用户名: " + strings.Join(e.Usernames, "、")
}

// ResetPassword 修改管理员的密码，返回用户名和明文密码。username 为空时要求只有一个管理员，password 为空时随机生成
func (s *UserService) ResetPassword(username, password string) (string, string, error) {
	if password == "" {
		password = rand.Text()
	} else if !validPassword(password) {
		return "", "", ErrPasswordInvalid
	}
	user, err := s.findAdmin(username)
	if err != nil {
		return "", "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", "", err
	}
	return user.Username, password, s.db.Model(user).Update("password_hash", string(hash)).Error
}

func (s *UserService) findAdmin(username string) (*model.User, error) {
	var users []model.User
	if username != "" {
		if err := s.db.Where(&model.User{Username: username}).Find(&users).Error; err != nil {
			return nil, err
		}
		switch {
		case len(users) == 0:
			return nil, ErrUserNotFound
		case !users[0].Role.CanLogin():
			return nil, ErrUserNotAdmin
		}
		return &users[0], nil
	}
	if err := s.db.Where("role = ?", model.RoleAdmin).Order("id").Find(&users).Error; err != nil {
		return nil, err
	}
	switch len(users) {
	case 0:
		return nil, ErrNoAdmin
	case 1:
		return &users[0], nil
	}
	names := make([]string, len(users))
	for i := range users {
		names[i] = users[i].Username
	}
	return nil, &AmbiguousAdminError{Usernames: names}
}

// upgradeLegacy 处理旧库：旧的 users 表只有管理员，加列后 uuid 为空串、角色为默认的 user。
// 新建的用户总有 UUID，所以 uuid 为空串的行就是旧管理员
func (s *UserService) upgradeLegacy() error {
	var legacy []model.User
	if err := s.db.Where("uuid = ?", "").Find(&legacy).Error; err != nil {
		return err
	}
	for _, u := range legacy {
		err := s.db.Model(&model.User{ID: u.ID}).Updates(map[string]any{"role": model.RoleAdmin, "enabled": true, "uuid": uuid.NewString()}).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *UserService) fillSubTokens() error {
	var users []model.User
	if err := s.db.Select("id").Where("sub_token = ?", "").Find(&users).Error; err != nil {
		return err
	}
	for i := range users {
		if err := s.db.Model(&users[i]).Update("sub_token", users[i].NewSubToken()).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *UserService) List(q UserQuery) ([]UserRecord, int64, error) {
	now := s.now()
	filtered := func() *gorm.DB {
		tx := s.db.Model(&model.User{}).Joins("LEFT JOIN plans ON plans.id = users.plan_id")
		if q.Q != "" {
			like := "%" + likeEscaper.Replace(q.Q) + "%"
			tx = tx.Where("users.username LIKE ? ESCAPE '!' OR users.remark LIKE ? ESCAPE '!'", like, like)
		}
		if q.Role != "" {
			tx = tx.Where("users.role = ?", q.Role)
		}
		if q.PlanID != nil {
			tx = tx.Where("users.plan_id = ?", *q.PlanID)
		}
		if q.Status != "" {
			tx = s.whereStatus(tx, q.Status, now)
		}
		return tx
	}
	var total int64
	if err := filtered().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []model.User
	err := filtered().Select("users.*").Order("users.id DESC").Offset((q.Page - 1) * q.Size).Limit(q.Size).Find(&users).Error
	if err != nil {
		return nil, 0, err
	}
	planIDs := make([]uint, 0, len(users))
	for _, u := range users {
		if u.PlanID != 0 {
			planIDs = append(planIDs, u.PlanID)
		}
	}
	var plans []model.Plan
	if len(planIDs) > 0 {
		if err := s.db.Where("id IN ?", planIDs).Find(&plans).Error; err != nil {
			return nil, 0, err
		}
	}
	byID := make(map[uint]*model.Plan, len(plans))
	for i := range plans {
		byID[plans[i].ID] = &plans[i]
	}
	records := make([]UserRecord, len(users))
	for i, u := range users {
		plan := byID[u.PlanID]
		records[i] = UserRecord{User: u, Plan: plan, Status: u.Status(plan, now)}
	}
	return records, total, nil
}

// likeEscaper 转义 LIKE 通配符；用 ! 作转义符，sqlite 和 mysql 对它的写法相同
var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// whereStatus 是 model.User.Status 的 SQL 写法，两处的条件和顺序必须一致；无套餐按关联不到套餐判断
func (s *UserService) whereStatus(tx *gorm.DB, status model.UserStatus, now time.Time) *gorm.DB {
	const (
		hasPlan    = "plans.id IS NOT NULL"
		expired    = "users.expire_at IS NOT NULL AND users.expire_at <= ?"
		notExpired = "(users.expire_at IS NULL OR users.expire_at > ?)"
		exhausted  = "plans.traffic_limit > 0 AND users.traffic_up + users.traffic_down >= plans.traffic_limit"
	)
	switch status {
	case model.UserDisabled:
		return tx.Where("users.enabled = ?", false)
	case model.UserNoPlan:
		return tx.Where("users.enabled = ?", true).Where("plans.id IS NULL")
	case model.UserExpired:
		return tx.Where("users.enabled = ?", true).Where(hasPlan).Where(expired, now)
	case model.UserExhausted:
		return tx.Where("users.enabled = ?", true).Where(hasPlan).Where(notExpired, now).Where(exhausted)
	case model.UserActive:
		return tx.Where("users.enabled = ?", true).Where(hasPlan).Where(notExpired, now).Not(exhausted)
	default:
		panic("未知的用户状态: " + string(status))
	}
}

func (s *UserService) Create(in UserInput) (*UserRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	if in.Role.CanLogin() && in.Password == "" {
		return nil, ErrPasswordInvalid
	}
	hash, err := in.hashPassword()
	if err != nil {
		return nil, err
	}
	user := model.User{
		Username: in.Username, PasswordHash: hash, Role: in.Role, Remark: in.Remark, Enabled: in.Enabled,
		UUID: uuid.NewString(), PlanID: in.PlanID, ExpireAt: in.ExpireAt, CreatedAt: s.now(),
	}
	user.NewSubToken()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.checkUsernameFree(tx, in.Username, 0); err != nil {
			return err
		}
		if err := s.scheduleReset(tx, &user); err != nil {
			return err
		}
		return tx.Create(&user).Error
	})
	if err != nil {
		return nil, err
	}
	return s.record(&user)
}

// Update 整体修改用户，UUID 和已用流量不变；actorID 是当前登录的管理员
func (s *UserService) Update(actorID, id uint, in UserInput) (*UserRecord, error) {
	in, err := in.normalize()
	if err != nil {
		return nil, err
	}
	if id == actorID && (!in.Enabled || !in.Role.CanLogin()) {
		return nil, ErrUserProtected
	}
	// bcrypt 较慢，放在事务外计算；没填新密码时在事务内沿用原哈希
	newHash, err := in.hashPassword()
	if err != nil {
		return nil, err
	}
	var user model.User
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// 加锁避免与自动清零互相用旧值覆盖；sqlite 的写事务本身互斥
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).First(&user, id).Error; err != nil {
			return err
		}
		if err := s.checkUsernameFree(tx, in.Username, id); err != nil {
			return err
		}
		hash := newHash
		if in.Role.CanLogin() && in.Password == "" {
			if user.PasswordHash == "" {
				return ErrPasswordInvalid
			}
			hash = user.PasswordHash
		}
		user.Username, user.PasswordHash, user.Role, user.Remark = in.Username, hash, in.Role, in.Remark
		user.Enabled, user.PlanID, user.ExpireAt = in.Enabled, in.PlanID, in.ExpireAt
		if err := s.scheduleReset(tx, &user); err != nil {
			return err
		}
		// 流量由节点上报累加，整行写回会覆盖期间新增的
		return tx.Omit("traffic_up", "traffic_down").Save(&user).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.record(&user)
}

func (s *UserService) Delete(actorID, id uint) error {
	if id == actorID {
		return ErrUserProtected
	}
	res := s.db.Delete(&model.User{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *UserService) ResetUUID(id uint) (*UserRecord, error) {
	return s.update(id, map[string]any{"uuid": uuid.NewString()})
}

// ResetSubscription 同时更换订阅令牌和 UUID：拿到旧订阅地址的人已经能读到 UUID
func (s *UserService) ResetSubscription(id uint) (*UserRecord, error) {
	return s.update(id, map[string]any{"uuid": uuid.NewString(), "sub_token": new(model.User).NewSubToken()})
}

func (s *UserService) ResetTraffic(id uint) (*UserRecord, error) {
	return s.update(id, map[string]any{"traffic_up": 0, "traffic_down": 0})
}

func (s *UserService) update(id uint, fields map[string]any) (*UserRecord, error) {
	res := s.db.Model(&model.User{ID: id}).Updates(fields)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrUserNotFound
	}
	var user model.User
	if err := s.db.First(&user, id).Error; err != nil {
		return nil, err
	}
	return s.record(&user)
}

func (s *UserService) record(user *model.User) (*UserRecord, error) {
	var plan *model.Plan
	if user.PlanID != 0 {
		plan = &model.Plan{}
		err := s.db.First(plan, user.PlanID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			plan = nil
		} else if err != nil {
			return nil, err
		}
	}
	return &UserRecord{User: *user, Plan: plan, Status: user.Status(plan, s.now())}, nil
}

// checkUsernameFree 检查用户名是否被 exceptID 以外的用户占用；唯一索引兜底并发创建
func (s *UserService) checkUsernameFree(tx *gorm.DB, username string, exceptID uint) error {
	var count int64
	if err := tx.Model(&model.User{}).Where(&model.User{Username: username}).Where("id <> ?", exceptID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrUsernameExists
	}
	return nil
}

// scheduleReset 按用户当前的套餐和到期时间计算下次清零流量的时间；套餐不存在时返回 ErrUserPlanMissing
func (s *UserService) scheduleReset(tx *gorm.DB, user *model.User) error {
	var plan *model.Plan
	if user.PlanID != 0 {
		plan = &model.Plan{}
		err := tx.First(plan, user.PlanID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrUserPlanMissing
		}
		if err != nil {
			return err
		}
	}
	schedule, err := newTrafficSchedule(tx, s.now())
	if err != nil {
		return err
	}
	user.ScheduleTrafficReset(plan, schedule.now, schedule.loc)
	return nil
}
