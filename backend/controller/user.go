package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"x-ui/backend/middleware"
	"x-ui/backend/model"
	"x-ui/backend/service"
	"x-ui/backend/view"
)

var (
	userPageSizes = []int{20, 50, 100}
	errUserQuery  = errors.New("查询参数不正确")
	errUserBody   = errors.New("请求内容不正确")
)

type UserController struct {
	users *service.UserService
}

func NewUserController(users *service.UserService) *UserController {
	return &UserController{users: users}
}

type userView struct {
	ID             uint             `json:"id"`
	Username       string           `json:"username"`
	Remark         string           `json:"remark"`
	Role           model.Role       `json:"role"`
	Enabled        bool             `json:"enabled"`
	UUID           string           `json:"uuid"`
	PlanID         uint             `json:"plan_id"`
	TrafficUp      int64            `json:"traffic_up"`
	TrafficDown    int64            `json:"traffic_down"`
	TrafficResetAt *time.Time       `json:"traffic_reset_at"`
	ExpireAt       *time.Time       `json:"expire_at"`
	Status         model.UserStatus `json:"status"`
	CreatedAt      time.Time        `json:"created_at"`
}

type userListView struct {
	Items []userView `json:"items"`
	Total int64      `json:"total"`
}

func (u *UserController) view(r *service.UserRecord) userView {
	return userView{
		ID: r.ID, Username: r.Username, Remark: r.Remark, Role: r.Role, Enabled: r.Enabled, UUID: r.UUID, PlanID: r.PlanID,
		TrafficUp: r.TrafficUp, TrafficDown: r.TrafficDown, TrafficResetAt: r.TrafficResetAt, ExpireAt: r.ExpireAt, Status: r.Status, CreatedAt: r.CreatedAt,
	}
}

// query 解析列表参数：page 从 1 开始，size 只能是 userPageSizes 之一，plan 为套餐 id 或 none
func (u *UserController) query(c *gin.Context) (service.UserQuery, bool) {
	q := service.UserQuery{Page: 1, Size: userPageSizes[0], Q: c.Query("q"), Status: model.UserStatus(c.Query("status")), Role: model.Role(c.Query("role"))}
	if v := c.Query("page"); v != "" {
		page, err := strconv.Atoi(v)
		if err != nil || page < 1 {
			return q, false
		}
		q.Page = page
	}
	if v := c.Query("size"); v != "" {
		size, err := strconv.Atoi(v)
		if err != nil || !slices.Contains(userPageSizes, size) {
			return q, false
		}
		q.Size = size
	}
	if q.Status != "" && !q.Status.Valid() || q.Role != "" && !q.Role.Valid() {
		return q, false
	}
	switch v := c.Query("plan"); v {
	case "":
	case "none":
		q.PlanID = new(uint)
	default:
		id, err := strconv.ParseUint(v, 10, 32)
		if err != nil || id == 0 {
			return q, false
		}
		planID := uint(id)
		q.PlanID = &planID
	}
	return q, true
}

func (u *UserController) List(c *gin.Context) {
	q, ok := u.query(c)
	if !ok {
		view.Fail(c, http.StatusBadRequest, errUserQuery.Error())
		return
	}
	records, total, err := u.users.List(q)
	if err != nil {
		u.fail(c, err)
		return
	}
	items := make([]userView, len(records))
	for i := range records {
		items[i] = u.view(&records[i])
	}
	view.OK(c, userListView{Items: items, Total: total})
}

func (u *UserController) Create(c *gin.Context) {
	var in service.UserInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, errUserBody.Error())
		return
	}
	u.respond(c)(u.users.Create(in))
}

func (u *UserController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	var in service.UserInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, errUserBody.Error())
		return
	}
	u.respond(c)(u.users.Update(middleware.CurrentUser(c).ID, id, in))
}

func (u *UserController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	if err := u.users.Delete(middleware.CurrentUser(c).ID, id); err != nil {
		u.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (u *UserController) ResetUUID(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	u.respond(c)(u.users.ResetUUID(id))
}

func (u *UserController) ResetTraffic(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	u.respond(c)(u.users.ResetTraffic(id))
}

// respond 返回一个按 service 结果写响应的函数，便于直接接收 service 的两个返回值
func (u *UserController) respond(c *gin.Context) func(*service.UserRecord, error) {
	return func(r *service.UserRecord, err error) {
		if err != nil {
			u.fail(c, err)
			return
		}
		view.OK(c, u.view(r))
	}
}

func (u *UserController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrUserNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrUserProtected):
		view.Fail(c, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrUsernameExists):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrUserInvalid), errors.Is(err, service.ErrRoleInvalid),
		errors.Is(err, service.ErrPasswordInvalid), errors.Is(err, service.ErrUserPlanMissing):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
