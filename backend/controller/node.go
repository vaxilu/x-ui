package controller

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
	"x-ui/proxy"
)

type NodeController struct {
	nodes   *service.NodeService
	status  *service.NodeStatusStore
	cores   *service.CoreStatusStore
	version string
}

func NewNodeController(nodes *service.NodeService, status *service.NodeStatusStore, cores *service.CoreStatusStore, version string) *NodeController {
	return &NodeController{nodes: nodes, status: status, cores: cores, version: version}
}

type nodeView struct {
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Remark  string `json:"remark"`
	// 指定的内核版本，正在运行的版本在 Cores 中
	XrayVersion   string                `json:"xray_version"`
	GroupIDs      []uint                `json:"group_ids"`
	Protocols     []proxy.Protocol      `json:"protocols"`
	Online        bool                  `json:"online"`
	ReportedAt    *time.Time            `json:"reported_at"`
	ServerVersion string                `json:"server_version"`
	UpdateFailed  bool                  `json:"update_failed"`
	System        *service.SystemStatus `json:"system"`
	// 只列出面板启动后同步过的内核
	Cores []coreView `json:"cores"`
}

type coreView struct {
	Core     proxy.Core           `json:"core"`
	Version  string               `json:"version"`
	Online   bool                 `json:"online"`
	SyncedAt time.Time            `json:"synced_at"`
	Errors   []proxy.InboundError `json:"errors"`
}

type nodeDetailView struct {
	nodeView
	Token string `json:"token"`
	// 安装命令使用的节点服务端版本，与面板相同
	InstallVersion string `json:"install_version"`
}

type tokenView struct {
	Token string `json:"token"`
}

// view 合并节点数据与内存中的运行状态
func (n *NodeController) view(node *service.NodeRecord) nodeView {
	v := nodeView{ID: node.ID, Name: node.Name, Address: node.Address, Remark: node.Remark, XrayVersion: node.XrayVersion, GroupIDs: node.GroupIDs, Protocols: node.Protocols}
	if v.Protocols == nil {
		v.Protocols = []proxy.Protocol{}
	}
	if v.GroupIDs == nil {
		v.GroupIDs = []uint{}
	}
	st, online, ok := n.status.Get(node.ID)
	if ok {
		v.Online = online
		v.ReportedAt = &st.ReportedAt
		v.ServerVersion = st.ServerVersion
		v.UpdateFailed = st.UpdateFailed
		v.System = &st.System
	}
	v.Cores = []coreView{}
	for _, core := range proxy.Cores {
		if st, online, ok := n.cores.Get(node.ID, core); ok {
			v.Cores = append(v.Cores, coreView{Core: core, Version: st.Version, Online: online, SyncedAt: st.SyncedAt, Errors: st.Errors})
		}
	}
	return v
}

func (n *NodeController) detail(node *service.NodeRecord) nodeDetailView {
	return nodeDetailView{nodeView: n.view(node), Token: node.Token, InstallVersion: n.version}
}

func (n *NodeController) List(c *gin.Context) {
	nodes, err := n.nodes.List()
	if err != nil {
		n.fail(c, err)
		return
	}
	views := make([]nodeView, len(nodes))
	for i := range nodes {
		views[i] = n.view(&nodes[i])
	}
	view.OK(c, views)
}

func (n *NodeController) Get(c *gin.Context) {
	id, ok := parseID(c, service.ErrNodeNotFound)
	if !ok {
		return
	}
	node, err := n.nodes.Get(id)
	if err != nil {
		n.fail(c, err)
		return
	}
	view.OK(c, n.detail(node))
}

func (n *NodeController) Create(c *gin.Context) {
	var in service.NewNodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrNodeInvalid.Error())
		return
	}
	node, err := n.nodes.Create(in)
	if err != nil {
		n.fail(c, err)
		return
	}
	view.OK(c, n.detail(node))
}

func (n *NodeController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrNodeNotFound)
	if !ok {
		return
	}
	var in service.NodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrNodeInvalid.Error())
		return
	}
	node, err := n.nodes.Update(id, in)
	if err != nil {
		n.fail(c, err)
		return
	}
	view.OK(c, n.view(node))
}

type xrayVersionRequest struct {
	NodeIDs []uint `json:"node_ids"`
	Version string `json:"version"`
}

// SetXrayVersion 批量指定节点的内核版本
func (n *NodeController) SetXrayVersion(c *gin.Context) {
	var req xrayVersionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrNodeInvalid.Error())
		return
	}
	if err := n.nodes.SetXrayVersion(req.NodeIDs, req.Version); err != nil {
		n.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (n *NodeController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrNodeNotFound)
	if !ok {
		return
	}
	if err := n.nodes.Delete(id); err != nil {
		n.fail(c, err)
		return
	}
	n.status.Delete(id)
	n.cores.Delete(id)
	view.OK(c, nil)
}

func (n *NodeController) ResetToken(c *gin.Context) {
	id, ok := parseID(c, service.ErrNodeNotFound)
	if !ok {
		return
	}
	token, err := n.nodes.ResetToken(id)
	if err != nil {
		n.fail(c, err)
		return
	}
	view.OK(c, tokenView{Token: token})
}

func (n *NodeController) fail(c *gin.Context, err error) {
	var inboundErr *service.NodeInboundError
	switch {
	// 409 表示节点名称重复，入站的端口冲突也归为 400
	case errors.As(err, &inboundErr) && inboundErr.Invalid():
		view.Fail(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrNodeNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrNodeNameExists):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrNodeInvalid), errors.Is(err, service.ErrNodeGroupMissing):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
