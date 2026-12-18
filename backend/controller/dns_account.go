package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type DNSAccountController struct {
	accounts *service.DNSAccountService
}

func NewDNSAccountController(accounts *service.DNSAccountService) *DNSAccountController {
	return &DNSAccountController{accounts: accounts}
}

type dnsAccountView struct {
	ID               uint                  `json:"id"`
	Name             string                `json:"name"`
	Provider         service.DNSProviderID `json:"provider"`
	Credentials      map[string]string     `json:"credentials"`
	Configured       []string              `json:"configured"`
	CertificateCount int64                 `json:"certificate_count"`
}

func (d *DNSAccountController) view(r *service.DNSAccountRecord) dnsAccountView {
	return dnsAccountView{ID: r.ID, Name: r.Name, Provider: r.Provider, Credentials: r.Credentials, Configured: r.Configured, CertificateCount: r.CertificateCount}
}

func (d *DNSAccountController) Providers(c *gin.Context) {
	view.OK(c, service.DNSProviders)
}

func (d *DNSAccountController) List(c *gin.Context) {
	records, err := d.accounts.List()
	if err != nil {
		d.fail(c, err)
		return
	}
	views := make([]dnsAccountView, len(records))
	for i := range records {
		views[i] = d.view(&records[i])
	}
	view.OK(c, views)
}

func (d *DNSAccountController) Create(c *gin.Context) {
	var in service.DNSAccountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrDNSAccountInvalid.Error())
		return
	}
	record, err := d.accounts.Create(in)
	if err != nil {
		d.fail(c, err)
		return
	}
	view.OK(c, d.view(record))
}

func (d *DNSAccountController) Update(c *gin.Context) {
	id, ok := parseID(c, service.ErrDNSAccountNotFound)
	if !ok {
		return
	}
	var in service.DNSAccountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrDNSAccountInvalid.Error())
		return
	}
	record, err := d.accounts.Update(id, in)
	if err != nil {
		d.fail(c, err)
		return
	}
	view.OK(c, d.view(record))
}

func (d *DNSAccountController) Delete(c *gin.Context) {
	id, ok := parseID(c, service.ErrDNSAccountNotFound)
	if !ok {
		return
	}
	if err := d.accounts.Delete(id); err != nil {
		d.fail(c, err)
		return
	}
	view.OK(c, nil)
}

func (d *DNSAccountController) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrDNSAccountNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrDNSAccountNameExists), errors.Is(err, service.ErrDNSAccountInUse):
		view.Fail(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrDNSAccountInvalid):
		view.Fail(c, http.StatusBadRequest, err.Error())
	default:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	}
}
