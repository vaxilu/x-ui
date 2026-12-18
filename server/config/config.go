package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/ini.v1"
)

const (
	DefaultDir = "/etc/x-ui-server"
	FileName   = "server.conf"
)

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Config struct {
	// PanelURL 不带末尾的 /，可直接拼接接口路径
	PanelURL string `ini:"panel_url"`
	Token    string `ini:"token"`
}

// Load 读取 dir 下的 server.conf；文件由安装命令写入，不存在时直接报错
func Load(dir string) (Config, error) {
	var c Config
	path := filepath.Join(dir, FileName)
	// 只认整行注释，与面板配置保持一致
	file, err := ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: true}, path)
	if err != nil {
		return c, fmt.Errorf("读取 %s: %w", path, err)
	}
	if err := file.StrictMapTo(&c); err != nil {
		return c, fmt.Errorf("解析 %s: %w", path, err)
	}

	if c.PanelURL == "" {
		return c, fmt.Errorf("%s: panel_url 不能为空", path)
	}
	u, err := url.Parse(c.PanelURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return c, fmt.Errorf("%s: panel_url 须为 http 或 https 开头的完整地址，实际为 %q", path, c.PanelURL)
	}
	c.PanelURL = strings.TrimRight(c.PanelURL, "/")

	// 令牌内容不写进错误信息
	if c.Token == "" {
		return c, fmt.Errorf("%s: token 不能为空", path)
	}
	if !tokenPattern.MatchString(c.Token) {
		return c, fmt.Errorf("%s: token 须为 64 位小写十六进制字符串（实际 %d 个字符）", path, len(c.Token))
	}
	return c, nil
}
