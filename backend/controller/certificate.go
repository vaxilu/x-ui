package controller

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type CertificateController struct {
	certs *service.CertificateService
}

func NewCertificateController(certs *service.CertificateService) *CertificateController {
	return &CertificateController{certs: certs}
}

type certificateView struct {
	ID            uint                `json:"id"`
	Name          string              `json:"name"`
	Source        service.CertSource  `json:"source"`
	Domains       service.Domains     `json:"domains"`
	DNSAccountID  uint                `json:"dns_account_id"`
	KeyType       service.CertKeyType `json:"key_type"`
	AutoRenew     bool                `json:"auto_renew"`
	Status        service.CertStatus  `json:"status"`
	Issuing       bool                `json:"issuing"`
	LastError     string              `json:"last_error"`
	LastAttemptAt *time.Time          `json:"last_attempt_at"`
	NextAttemptAt *time.Time          `json:"next_attempt_at"`
	Issuer        string              `json:"issuer"`
	NotBefore     *time.Time          `json:"not_before"`
	NotAfter      *time.Time          `json:"not_after"`
	InboundCount  int64               `json:"inbound_count"`
}

func (cc *CertificateController) view(r *service.CertificateRecord) certificateView {
	return certificateView{
		ID: r.ID, Name: r.Name, Source: r.Source, Domains: r.Domains, DNSAccountID: r.DNSAccountID,
		KeyType: r.KeyType, AutoRenew: r.AutoRenew, Status: r.Status, Issuing: r.Issuing, LastError: r.LastError,
		LastAttemptAt: r.LastAttemptAt, NextAttemptAt: r.NextAttemptAt, Issuer: r.Issuer,
		NotBefore: r.NotBefore, NotAfter: r.NotAfter, InboundCount: r.InboundCount,
	}
}

func (cc *CertificateController) List(c *gin.Context) {
	records, err := cc.certs.List()
	if err != nil {
		cc.fail(c, err)
		return
	}
	views := make([]certificateView, len(records))
	for i := range records {
		views[i] = cc.view(&records[i])
	}
	view.OK(c, views)
}

func (cc *CertificateController) Create(c *gin.Context) {
	var in service.CertificateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrCertificateInvalid.Error())
		return
	}
	record, err := cc.certs.Create(in)
	if err != nil {
		cc.fail(c, err)
		return
	}
	view.OK(c, cc.view(record))
}

func (cc *CertificateController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrCertificateNotFound)
	if !ok {
		return
	}
	var in service.CertificateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrCertificateInvalid.Error())
		return
	}
	record, err := cc.certs.Update(id, in)
	if err != nil {
		cc.fail(c, err)
		return
	}
	view.OK(c, cc.view(record))
}

func (cc *CertificateController) Renew(c *gin.Context) {
	id, ok := parseID(c, service.ErrCertificateNotFound)
	if !ok {
		return
	}
	record, err := cc.certs.Renew(id)
	if err != nil {
		cc.fail(c, err)
		return
	}
	view.OK(c, cc.view(record))
}

func (cc *CertificateController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrCertificateNotFound)
	if !ok {
		return
	}
	if err := cc.certs.Delete(id); err != nil {
		cc.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (cc *CertificateController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrCertificateNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrCertificateNameExists), errors.Is(err, service.ErrCertificateInUse), errors.Is(err, service.ErrCertificateBusy):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrCertificateDomainsInUse):
		view.Fail(c, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, service.ErrCertificateInvalid):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
