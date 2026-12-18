package view

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Response 是所有接口的统一响应体，成功与否由 HTTP 状态码表示
type Response struct {
	Msg  string `json:"msg,omitempty"`
	Data any    `json:"data,omitempty"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Response{Data: data})
}

func Fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, Response{Msg: msg})
}
