package controller

import (
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"x-ui/backend/middleware"
	"x-ui/backend/service"
	"x-ui/backend/view"
	"x-ui/proxy"
)

// ServerController 处理节点服务端和内核调用的接口
type ServerController struct {
	status *service.NodeStatusStore
	cores  *service.CoreSyncService
}

func NewServerController(status *service.NodeStatusStore, cores *service.CoreSyncService) *ServerController {
	return &ServerController{status: status, cores: cores}
}

type reportRequest struct {
	ServerVersion string                `json:"server_version"`
	System        *service.SystemStatus `json:"system"`
}

func (s *ServerController) Report(c *gin.Context) {
	var req reportRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.System == nil ||
		utf8.RuneCountInString(req.ServerVersion) > 64 ||
		req.System.CPU < 0 || req.System.CPU > 100 {
		view.Fail(c, http.StatusBadRequest, "上报内容不合法")
		return
	}
	s.status.Report(middleware.CurrentNode(c).ID, req.ServerVersion, *req.System)
	view.OK(c, nil)
}

// SyncCore 接收内核上报的流量、在线 IP 和入站错误，返回它应运行的配置
func (s *ServerController) SyncCore(c *gin.Context) {
	core := proxy.Core(c.Param("core"))
	if !slices.Contains(proxy.Cores, core) {
		view.Fail(c, http.StatusNotFound, "内核不存在")
		return
	}
	var req proxy.SyncRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrSyncInvalid.Error())
		return
	}
	resp, err := s.cores.Sync(middleware.CurrentNode(c).ID, core, req)
	switch {
	case errors.Is(err, service.ErrSyncInvalid):
		view.Fail(c, http.StatusBadRequest, err.Error())
	case err != nil:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	default:
		view.OK(c, resp)
	}
}
