package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"x-ui/backend/model"
	"x-ui/backend/service"
	"x-ui/backend/view"
)

const contextUserKey = "user"

type Auth struct {
	users  *service.UserService
	tokens *service.TokenService
}

func NewAuth(users *service.UserService, tokens *service.TokenService) *Auth {
	return &Auth{users: users, tokens: tokens}
}

// RequireLogin 校验 Authorization: Bearer <token>，且 token 对应的用户仍然存在、仍能登录后台、
// 没有改过密码，并把用户放进上下文供 CurrentUser 读取
func (a *Auth) RequireLogin(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || token == "" {
		view.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}
	claims, err := a.tokens.Parse(token)
	var id uint
	if err == nil {
		id, err = claims.UserID()
	}
	if err != nil {
		view.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
		return
	}
	user, err := a.users.GetLoginUser(id)
	if errors.Is(err, service.ErrUserNotFound) || err == nil && !claims.ValidFor(user) {
		view.Fail(c, http.StatusUnauthorized, "登录已失效，请重新登录")
		return
	}
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	c.Set(contextUserKey, user)
	c.Next()
}

// CurrentUser 只能在 RequireLogin 之后的处理函数中调用
func CurrentUser(c *gin.Context) *model.User {
	return c.MustGet(contextUserKey).(*model.User)
}
