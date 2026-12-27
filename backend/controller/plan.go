package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/model"
	"x-ui/backend/service"
	"x-ui/backend/view"
)

type PlanController struct {
	plans *service.PlanService
}

func NewPlanController(plans *service.PlanService) *PlanController {
	return &PlanController{plans: plans}
}

type planView struct {
	ID               uint               `json:"id"`
	Name             string             `json:"name"`
	SubscriptionName string             `json:"subscription_name"`
	Remark           string             `json:"remark"`
	GroupIDs         []uint             `json:"group_ids"`
	TrafficLimit     int64              `json:"traffic_limit"`
	TrafficReset     model.TrafficReset `json:"traffic_reset"`
	SpeedLimit       uint               `json:"speed_limit"`
	DeviceLimit      uint               `json:"device_limit"`
	UserCount        int64              `json:"user_count"`
}

func (p *PlanController) view(r *service.PlanRecord) planView {
	groups := r.GroupIDs
	if groups == nil {
		groups = []uint{}
	}
	return planView{
		ID: r.ID, Name: r.Name, SubscriptionName: r.SubscriptionName, Remark: r.Remark, GroupIDs: groups,
		TrafficLimit: r.TrafficLimit, TrafficReset: r.TrafficReset, SpeedLimit: r.SpeedLimit, DeviceLimit: r.DeviceLimit, UserCount: r.UserCount,
	}
}

func (p *PlanController) List(c *gin.Context) {
	plans, err := p.plans.List()
	if err != nil {
		p.fail(c, err)
		return
	}
	views := make([]planView, len(plans))
	for i := range plans {
		views[i] = p.view(&plans[i])
	}
	view.OK(c, views)
}

func (p *PlanController) Create(c *gin.Context) {
	var in service.PlanInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrPlanInvalid.Error())
		return
	}
	plan, err := p.plans.Create(in)
	if err != nil {
		p.fail(c, err)
		return
	}
	view.OK(c, p.view(plan))
}

func (p *PlanController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrPlanNotFound)
	if !ok {
		return
	}
	var in service.PlanInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrPlanInvalid.Error())
		return
	}
	plan, err := p.plans.Update(id, in)
	if err != nil {
		p.fail(c, err)
		return
	}
	view.OK(c, p.view(plan))
}

func (p *PlanController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrPlanNotFound)
	if !ok {
		return
	}
	if err := p.plans.Delete(id); err != nil {
		p.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (p *PlanController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrPlanNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrPlanNameExists), errors.Is(err, service.ErrPlanInUse):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrSubscriptionNameInvalid), errors.Is(err, service.ErrPlanInvalid), errors.Is(err, service.ErrPlanGroupMissing):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
