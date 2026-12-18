package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/middleware"
	"x-ui/backend/model"
	"x-ui/backend/service"
	"x-ui/backend/view"
)

type AuthController struct {
	users   *service.UserService
	tokens  *service.TokenService
	limiter *service.LoginLimiter
}

func NewAuthController(users *service.UserService, tokens *service.TokenService, limiter *service.LoginLimiter) *AuthController {
	return &AuthController{users: users, tokens: tokens, limiter: limiter}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token    string `json:"token"`
	Username string `json:"username"`
}

type meView struct {
	ID       uint       `json:"id"`
	Username string     `json:"username"`
	Role     model.Role `json:"role"`
}

func (a *AuthController) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Username == "" || req.Password == "" {
		view.Fail(c, http.StatusBadRequest, "请输入用户名和密码")
		return
	}
	ip := c.ClientIP()
	if !a.limiter.Allowed(ip) {
		view.Fail(c, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}
	user, err := a.users.Login(req.Username, req.Password)
	if errors.Is(err, service.ErrInvalidCredentials) {
		a.limiter.Fail(ip)
		view.Fail(c, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	a.limiter.Reset(ip)

	token, err := a.tokens.Issue(user.ID)
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	view.OK(c, loginResponse{Token: token, Username: user.Username})
}

func (a *AuthController) Me(c *gin.Context) {
	user := middleware.CurrentUser(c)
	view.OK(c, meView{ID: user.ID, Username: user.Username, Role: user.Role})
}
