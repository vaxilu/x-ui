package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type NodeGroupController struct {
	groups *service.NodeGroupService
}

func NewNodeGroupController(groups *service.NodeGroupService) *NodeGroupController {
	return &NodeGroupController{groups: groups}
}

type groupView struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	Remark    string `json:"remark"`
	NodeCount int64  `json:"node_count"`
}

func (g *NodeGroupController) view(r *service.GroupRecord) groupView {
	return groupView{ID: r.ID, Name: r.Name, Remark: r.Remark, NodeCount: r.NodeCount}
}

func (g *NodeGroupController) List(c *gin.Context) {
	groups, err := g.groups.List()
	if err != nil {
		g.fail(c, err)
		return
	}
	views := make([]groupView, len(groups))
	for i := range groups {
		views[i] = g.view(&groups[i])
	}
	view.OK(c, views)
}

func (g *NodeGroupController) Create(c *gin.Context) {
	var in service.GroupInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrGroupInvalid.Error())
		return
	}
	group, err := g.groups.Create(in)
	if err != nil {
		g.fail(c, err)
		return
	}
	view.OK(c, g.view(group))
}

func (g *NodeGroupController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrGroupNotFound)
	if !ok {
		return
	}
	var in service.GroupInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrGroupInvalid.Error())
		return
	}
	group, err := g.groups.Update(id, in)
	if err != nil {
		g.fail(c, err)
		return
	}
	view.OK(c, g.view(group))
}

func (g *NodeGroupController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrGroupNotFound)
	if !ok {
		return
	}
	if err := g.groups.Delete(id); err != nil {
		g.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (g *NodeGroupController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrGroupNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrGroupNameExists), errors.Is(err, service.ErrGroupInUse):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrGroupInvalid):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
