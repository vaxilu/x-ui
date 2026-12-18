package core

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
	// errBadRequest 表示面板认为上报内容不合法，重试同样的内容没有意义
	errBadRequest = errors.New("面板拒绝了上报内容")
	// errUnauthorized 表示面板重置了令牌或删除了节点
	errUnauthorized = errors.New("令牌无效")
)

// client 调用面板的同步接口
type client struct {
	url   string
	token string
	http  *http.Client
}

func newClient(panelURL, token string, name proxy.Core) *client {
	return &client{
		url:   panelURL + "/api/server/cores/" + string(name) + "/sync",
		token: token,
		http:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *client) sync(ctx context.Context, r proxy.SyncRequest) (proxy.SyncResponse, error) {
	var out struct {
		Msg  string             `json:"msg"`
		Data proxy.SyncResponse `json:"data"`
	}
	body, err := json.Marshal(r)
	if err != nil {
		return out.Data, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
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
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return out.Data, err
	}
	// 反向代理的错误页不是 JSON，此时 msg 为空，以状态码为准
	err = json.Unmarshal(raw, &out)

	switch resp.StatusCode {
	case http.StatusOK:
		if err != nil || out.Data.Revision == "" {
			return out.Data, errors.New("面板的响应格式不正确")
		}
		return out.Data, nil
	case http.StatusBadRequest:
		return out.Data, fmt.Errorf("%w: %s", errBadRequest, out.Msg)
	case http.StatusUnauthorized:
		return out.Data, errUnauthorized
	default:
		return out.Data, fmt.Errorf("面板返回 %s: %s", resp.Status, out.Msg)
	}
}
