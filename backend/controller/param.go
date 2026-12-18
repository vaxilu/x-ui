package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"x-ui/backend/view"
)

// parseID 解析路径参数 id；不是正整数时按资源不存在处理，用 notFound 作为错误信息
func parseID(c *gin.Context, notFound error) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		view.Fail(c, http.StatusNotFound, notFound.Error())
		return 0, false
	}
	return uint(id), true
}
