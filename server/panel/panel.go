// Package panel 是节点服务端访问面板的 HTTP 客户端
package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"x-ui/proxy"
)

var (
	// ErrBadRequest 面板认为上报内容不合法，重试同样的内容没有意义
	ErrBadRequest = errors.New("面板拒绝了上报内容")
	// ErrUnauthorized 令牌无效，通常是面板重置了令牌或删除了节点
	ErrUnauthorized = errors.New("令牌无效")
)

type Report struct {
	ServerVersion string `json:"server_version"`
	// 最近一次更新服务端或内核失败
	UpdateFailed bool   `json:"update_failed"`
	System       System `json:"system"`
}

// System 内存、磁盘单位为字节，网速为字节每秒，Uptime 为秒
type System struct {
	CPU       float64 `json:"cpu"`
	MemUsed   uint64  `json:"mem_used"`
	MemTotal  uint64  `json:"mem_total"`
	DiskUsed  uint64  `json:"disk_used"`
	DiskTotal uint64  `json:"disk_total"`
	NetUp     uint64  `json:"net_up"`
	NetDown   uint64  `json:"net_down"`
	Uptime    uint64  `json:"uptime"`
}

type Client struct {
	url   string
	token string
	http  *http.Client
}

// New 的 panelURL 不带末尾的 /
func New(panelURL, token string) *Client {
	return &Client{url: panelURL, token: token, http: &http.Client{Timeout: 15 * time.Second}}
}

// Report 上报一次，返回面板的答复
func (c *Client) Report(ctx context.Context, r Report) (proxy.ReportResponse, error) {
	var out struct {
		Data proxy.ReportResponse `json:"data"`
	}
	body, err := json.Marshal(r)
	if err != nil {
		return out.Data, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/api/server/report", bytes.NewReader(body))
	if err != nil {
		return out.Data, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return out.Data, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
			return out.Data, fmt.Errorf("解析面板的答复: %w", err)
		}
		return out.Data, nil
	case http.StatusBadRequest:
		return out.Data, fmt.Errorf("%w: %s", ErrBadRequest, c.errorMsg(resp))
	case http.StatusUnauthorized:
		return out.Data, ErrUnauthorized
	default:
		return out.Data, fmt.Errorf("面板返回 %s: %s", resp.Status, c.errorMsg(resp))
	}
}

// errorMsg 取响应体里的 msg，最多 200 个字符；响应体不是预期的 JSON 时（如反向代理的错误页）返回原文开头
func (c *Client) errorMsg(resp *http.Response) string {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var v struct {
		Msg string `json:"msg"`
	}
	s := string(b)
	if json.Unmarshal(b, &v) == nil {
		s = v.Msg
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}
