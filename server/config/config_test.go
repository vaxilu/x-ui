package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func writeConf(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := writeConf(t, "# 注释\npanel_url = https://panel.example.com:54321/xui/\ntoken = "+validToken+"\n")
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.PanelURL != "https://panel.example.com:54321/xui" || c.Token != validToken {
		t.Fatalf("%+v", c)
	}
}

func TestLoadMissingFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Fatal("配置文件不存在时应报错")
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
		t.Fatal("不应自动生成配置文件")
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := map[string]struct{ conf, want string }{
		"缺 panel_url": {"token = " + validToken, "panel_url 不能为空"},
		"非 http 协议":   {"panel_url = ftp://a.com\ntoken = " + validToken, "panel_url"},
		"相对地址":        {"panel_url = a.com:54321\ntoken = " + validToken, "panel_url"},
		"缺主机":         {"panel_url = http://\ntoken = " + validToken, "panel_url"},
		"缺 token":     {"panel_url = http://a.com", "token 不能为空"},
		"token 大写":    {"panel_url = http://a.com\ntoken = " + strings.ToUpper(validToken), "token 须为"},
		"token 长度不对":  {"panel_url = http://a.com\ntoken = " + validToken[:63], "token 须为"},
		"token 带行尾注释": {"panel_url = http://a.com\ntoken = " + validToken + " # x", "token 须为"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConf(t, tc.conf))
			if err == nil {
				t.Fatal("应报错")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误信息 %q 不含 %q", err, tc.want)
			}
			if strings.Contains(err.Error(), validToken[:16]) {
				t.Fatalf("错误信息不能包含令牌: %q", err)
			}
		})
	}
}
