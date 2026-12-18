package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"x-ui/proxy"
)

// XrayReleasesURL 是发布 Xray 内核的仓库的 GitHub 接口
const XrayReleasesURL = "https://api.github.com/repos/vaxilu/x-ui-xray/releases"

// GitHub 限制未登录时每小时的请求次数，短时间内重复打开页面时用缓存
const coreReleaseCache = time.Minute

// CoreVersions 是可以安装的内核版本，Versions 从新到旧
type CoreVersions struct {
	Latest   string   `json:"latest"`
	Versions []string `json:"versions"`
}

// CoreReleaseService 查询已发布的内核版本
type CoreReleaseService struct {
	url  string
	http *http.Client
	now  func() time.Time

	mu        sync.Mutex
	cached    CoreVersions
	fetchedAt time.Time
}

func NewCoreReleaseService(url string, now func() time.Time) *CoreReleaseService {
	return &CoreReleaseService{url: url, http: &http.Client{Timeout: 15 * time.Second}, now: now}
}

// Versions 返回最近发布的版本；最新版以 GitHub 的 Latest 标记为准，不一定是最后发布的
func (s *CoreReleaseService) Versions(ctx context.Context) (CoreVersions, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached.Latest != "" && s.now().Sub(s.fetchedAt) < coreReleaseCache {
		return s.cached, nil
	}
	type release struct {
		Tag string `json:"tag_name"`
	}
	var latest release
	if err := s.get(ctx, "/latest", &latest); err != nil {
		return CoreVersions{}, err
	}
	var list []release
	if err := s.get(ctx, "?per_page=30", &list); err != nil {
		return CoreVersions{}, err
	}
	if !proxy.ValidVersion(latest.Tag) {
		return CoreVersions{}, fmt.Errorf("内核的版本号 %q 不合法", latest.Tag)
	}
	v := CoreVersions{Latest: latest.Tag}
	for _, r := range list {
		if proxy.ValidVersion(r.Tag) {
			v.Versions = append(v.Versions, r.Tag)
		}
	}
	if !slices.Contains(v.Versions, v.Latest) {
		v.Versions = append(v.Versions, v.Latest)
	}
	s.cached, s.fetchedAt = v, s.now()
	return v, nil
}

func (s *CoreReleaseService) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+path, nil)
	if err != nil {
		return err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("查询 %s: %s", req.URL, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}
