package controller

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type SubscriptionController struct {
	subs *service.SubscriptionService
}

func NewSubscriptionController(subs *service.SubscriptionService) *SubscriptionController {
	return &SubscriptionController{subs: subs}
}

type subscriptionView struct {
	Token string `json:"token"`
}

func (s *SubscriptionController) Get(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	s.respond(c)(s.subs.Token(id))
}

func (s *SubscriptionController) Reset(c *gin.Context) {
	id, ok := parseID(c, service.ErrUserNotFound)
	if !ok {
		return
	}
	s.respond(c)(s.subs.Reset(id))
}

func (s *SubscriptionController) respond(c *gin.Context) func(string, error) {
	return func(token string, err error) {
		if errors.Is(err, service.ErrUserNotFound) {
			view.Fail(c, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			_ = c.Error(err)
			view.Fail(c, http.StatusInternalServerError, "服务器错误")
			return
		}
		view.OK(c, subscriptionView{Token: token})
	}
}

func (s *SubscriptionController) Templates(c *gin.Context) {
	templates, err := s.subs.Templates()
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	view.OK(c, templates)
}

// UpdateTemplate 保存一种格式的模板，content 为空字符串时恢复默认
func (s *SubscriptionController) UpdateTemplate(c *gin.Context) {
	var in struct {
		SubscriptionName *service.SubscriptionName `json:"subscription_name"`
		Content          *string                   `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			view.Fail(c, http.StatusRequestEntityTooLarge, service.ErrTemplateTooLong.Error())
			return
		}
		view.Fail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	t, err := s.subs.SetTemplate(service.SubscriptionFormat(c.Param("format")), *in.Content, in.SubscriptionName)
	switch {
	case errors.Is(err, service.ErrTemplateFormat):
		view.Fail(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrSubscriptionNameInvalid):
		view.Fail(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrTemplateInvalid):
		view.Fail(c, http.StatusBadRequest, service.ErrTemplateInvalid.Error())
	case errors.Is(err, service.ErrTemplateTooLong):
		view.Fail(c, http.StatusRequestEntityTooLarge, err.Error())
	case err != nil:
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
	default:
		view.OK(c, t)
	}
}

// Content 输出订阅内容，供客户端凭令牌读取
func (s *SubscriptionController) Content(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	format, ok := s.format(c)
	if !ok {
		view.Fail(c, http.StatusBadRequest, "不支持的订阅格式")
		return
	}
	body, info, err := s.subs.Content(c.Param("token"), format)
	switch {
	case errors.Is(err, service.ErrSubscriptionNotFound):
		view.Fail(c, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, service.ErrSubscriptionUnavailable):
		view.Fail(c, http.StatusForbidden, err.Error())
		return
	case err != nil:
		// 这个路由不记录访问日志，c.Error 的内容不会输出
		log.Printf("生成订阅: %v", err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	usage := fmt.Sprintf("upload=%d; download=%d", info.TrafficUp, info.TrafficDown)
	if info.Plan.TrafficLimit > 0 {
		usage += fmt.Sprintf("; total=%d", info.Plan.TrafficLimit)
	}
	if info.ExpireAt != nil {
		usage += fmt.Sprintf("; expire=%d", info.ExpireAt.Unix())
	}
	c.Header("Subscription-Userinfo", usage)
	c.Header("Profile-Update-Interval", "12")
	contentType, ext := s.contentType(format)
	s.setName(c, info.Name, ext)
	c.Data(http.StatusOK, contentType, body)
}

// format 优先取 format 参数，没有时按 User-Agent 判断
func (s *SubscriptionController) format(c *gin.Context) (service.SubscriptionFormat, bool) {
	if v, ok := c.GetQuery("format"); ok {
		f := service.SubscriptionFormat(v)
		return f, f.Valid()
	}
	ua := strings.ToLower(c.Request.UserAgent())
	switch {
	case strings.Contains(ua, "stash"):
		return service.FormatStash, true
	// Hiddify 的 User-Agent 同时含 ClashMeta 和 sing-box，它的内核是 sing-box，所以先判断
	case strings.Contains(ua, "sing-box"):
		return service.FormatSingBox, true
	case strings.Contains(ua, "clash"), strings.Contains(ua, "mihomo"):
		return service.FormatClash, true
	default:
		return service.FormatLinks, true
	}
}

func (s *SubscriptionController) contentType(f service.SubscriptionFormat) (string, string) {
	switch f {
	case service.FormatClash, service.FormatStash:
		return "text/yaml; charset=utf-8", ".yaml"
	case service.FormatSingBox:
		return "application/json; charset=utf-8", ".json"
	case service.FormatLinks:
		return "text/plain; charset=utf-8", ".txt"
	default:
		panic("未知的订阅格式: " + string(f))
	}
}

func (s *SubscriptionController) setName(c *gin.Context, name, ext string) {
	if name == "" {
		name = "x-ui"
		ext = ""
	}
	title := name
	filename := name + ext
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if encoded, ok := strings.CutPrefix(disposition, "attachment; filename*="); ok {
		title = "base64:" + base64.StdEncoding.EncodeToString([]byte(name))
		disposition = `attachment; filename="x-ui` + ext + `"; filename*=` + encoded
	} else {
		disposition = fmt.Sprintf("attachment; filename=%q", filename)
	}
	c.Header("Profile-Title", title)
	c.Header("Content-Disposition", disposition)
}
