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

const contextNodeKey = "node"

type NodeAuth struct {
	nodes *service.NodeService
}

func NewNodeAuth(nodes *service.NodeService) *NodeAuth {
	return &NodeAuth{nodes: nodes}
}

// RequireNode 校验节点令牌 Authorization: Bearer <令牌>，并把节点放进上下文供 CurrentNode 读取
func (a *NodeAuth) RequireNode(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		view.Fail(c, http.StatusUnauthorized, "令牌无效")
		return
	}
	node, err := a.nodes.FindByToken(token)
	if errors.Is(err, service.ErrNodeNotFound) {
		view.Fail(c, http.StatusUnauthorized, "令牌无效")
		return
	}
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	c.Set(contextNodeKey, node)
	c.Next()
}

// CurrentNode 只能在 RequireNode 之后的处理函数中调用
func CurrentNode(c *gin.Context) *model.Node {
	return c.MustGet(contextNodeKey).(*model.Node)
}
