package service

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"x-ui/backend/model"
	"x-ui/proxy"
)

func templateEndpoints(t *testing.T, names ...string) []*endpoint {
	t.Helper()
	var endpoints []*endpoint
	for _, name := range names {
		e := testEndpoint(t, proxy.VLESS, proxy.Transport{Type: proxy.TCP}, proxy.Security{Type: proxy.SecurityNone}, `{}`)
		e.Name = name
		endpoints = append(endpoints, e)
	}
	return endpoints
}

func TestClashTemplate(t *testing.T) {
	const content = `
base: &base { type: select, proxies: [DIRECT] }
proxies:
  - { name: 自建, type: direct }
proxy-groups:
  - { name: 全部, type: select, proxies: [] }
  - { name: 无列表, type: select }
  - { name: 固定, type: select, proxies: [自动, DIRECT] }
  - { name: 正则, type: select, proxies: [DIRECT, /香港|hk/i, /HK/] }
  - { name: 没有匹配, type: select, proxies: [/日本/] }
  - { name: 没有匹配但有固定成员, type: select, proxies: [/日本/, DIRECT] }
  - { name: 客户端筛选, type: select, include-all: true, filter: 香港 }
  - &merged { <<: *base, name: 合并 }
  - { <<: *merged, name: 再次合并 }
dns:
  nameserver-policy: { z.example.com: 1.1.1.1, a.example.com: 8.8.8.8 }
rules: ["MATCH,全部"]
`
	template := &SubscriptionTemplate{Format: FormatClash, Content: content}
	body, err := template.encode(templateEndpoints(t, "香港 1", "HK 2", "美国 3"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Proxies []struct{ Name string }
		Groups  []struct {
			Name    string
			Proxies []string
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(body, &cfg); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	var proxies []string
	for _, p := range cfg.Proxies {
		proxies = append(proxies, p.Name)
	}
	if !slices.Equal(proxies, []string{"自建", "香港 1", "HK 2", "美国 3"}) {
		t.Errorf("proxies: %v", proxies)
	}
	all := []string{"香港 1", "HK 2", "美国 3"}
	want := map[string][]string{
		"全部":         all,
		"无列表":        all,
		"固定":         append([]string{"自动", "DIRECT"}, all...),
		"正则":         {"DIRECT", "香港 1", "HK 2"},
		"没有匹配":       all,
		"没有匹配但有固定成员": {"DIRECT"},
		"客户端筛选":      nil,
		"合并":         append([]string{"DIRECT"}, all...),
		"再次合并":       append([]string{"DIRECT"}, all...),
	}
	if len(cfg.Groups) != len(want) {
		t.Fatalf("分组数量: %d", len(cfg.Groups))
	}
	for _, g := range cfg.Groups {
		if !slices.Equal(g.Proxies, want[g.Name]) {
			t.Errorf("%s: 得到 %v，期望 %v", g.Name, g.Proxies, want[g.Name])
		}
	}
	if strings.Index(string(body), "z.example.com") > strings.Index(string(body), "a.example.com") {
		t.Errorf("应保留键的顺序:\n%s", body)
	}
}

func TestSingBoxTemplate(t *testing.T) {
	const content = `{
		"big": 9007199254740993,
		"outbounds": [
			{"type": "selector", "tag": "全部", "outbounds": ["自动"]},
			{"type": "urltest", "tag": "自动"},
			{"type": "urltest", "tag": "香港", "include": "香港|hk", "exclude": "/2$/"},
			{"type": "urltest", "tag": "日本", "include": "日本"},
			{"type": "direct", "tag": "direct"}
		]
	}`
	template := &SubscriptionTemplate{Format: FormatSingBox, Content: content}
	body, err := template.encode(templateEndpoints(t, "香港 1", "HK 2", "HK 3"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		tag     string
		members []string
	}{
		{"全部", []string{"自动", "香港 1", "HK 2", "HK 3"}},
		{"自动", []string{"香港 1", "HK 2", "HK 3"}},
		{"香港", []string{"香港 1", "HK 3"}},
		{"日本", []string{"香港 1", "HK 2", "HK 3"}},
		{"direct", nil}, {"香港 1", nil}, {"HK 2", nil}, {"HK 3", nil},
	}
	if len(cfg.Outbounds) != len(want) {
		t.Fatalf("出站数量: %d", len(cfg.Outbounds))
	}
	for i, o := range cfg.Outbounds {
		if o.Tag != want[i].tag || !slices.Equal(o.Outbounds, want[i].members) {
			t.Errorf("得到 %+v，期望 %+v", o, want[i])
		}
	}
	if s := string(body); !strings.Contains(s, "9007199254740993") || strings.Contains(s, "include") || strings.Contains(s, "exclude") {
		t.Errorf("大整数应原样保留，include、exclude 不应输出:\n%s", s)
	}
}

func TestSetTemplate(t *testing.T) {
	f := newSubFixture(t)
	f.inbound(t, 1, 1, nil)
	for format, contents := range map[SubscriptionFormat][]string{
		FormatClash: {"# 只有注释", "文字", "[]", "a: [", "proxies: x", "proxy-groups: {}", "proxy-groups: [x]", "proxy-groups: [null]",
			"proxy-groups: [{name: a, proxies: [/(/]}]"},
		FormatSingBox: {"null", "[]", "{", "{} {}", `{"outbounds":{}}`, `{"outbounds":[1]}`, `{"outbounds":[null]}`,
			`{"outbounds":[{},{}],"Outbounds":[{}]}`, `{"outbounds":[{"type":"selector","include":"("}]}`},
	} {
		for _, content := range contents {
			if _, err := f.subs.SetTemplate(format, content, nil); !errors.Is(err, ErrTemplateInvalid) {
				t.Errorf("%s %q: 期望 ErrTemplateInvalid，得到 %v", format, content, err)
			}
		}
	}
	if _, err := f.subs.SetTemplate(FormatLinks, "a: 1", nil); !errors.Is(err, ErrTemplateFormat) {
		t.Errorf("通用格式没有模板: %v", err)
	}
	long := "a: " + strings.Repeat("x", templateMaxLen)
	if _, err := f.subs.SetTemplate(FormatClash, long, nil); !errors.Is(err, ErrTemplateTooLong) {
		t.Errorf("超长: %v", err)
	}
	if _, err := f.subs.SetTemplate(FormatClash, long[:templateMaxLen], nil); err != nil {
		t.Errorf("刚好达到上限: %v", err)
	}

	if _, err := f.subs.SetTemplate(FormatClash, "mode: global", nil); err != nil {
		t.Fatal(err)
	}
	for format, want := range map[SubscriptionFormat]bool{FormatClash: true, FormatStash: false} {
		body, _, err := f.subs.Content(f.user.SubToken, format)
		if err != nil || strings.Contains(string(body), "mode: global") != want || !strings.Contains(string(body), "n1 VLESS") {
			t.Errorf("%s: %v\n%s", format, err, body)
		}
	}
	got, err := f.subs.SetTemplate(FormatClash, " \n", nil)
	if err != nil || got.Content != clashTemplate {
		t.Errorf("空内容应恢复默认模板: %+v %v", got, err)
	}
	var count int64
	if err := f.db.Model(&model.Setting{}).Count(&count).Error; err != nil || count != 0 {
		t.Errorf("恢复默认后不应留下记录: %d %v", count, err)
	}
}
