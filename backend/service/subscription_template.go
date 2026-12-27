package service

import (
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

// templateMaxLen 是 MySQL 的 TEXT 列能存的字节数
const templateMaxLen = 65535

var (
	ErrTemplateFormat  = errors.New("这种订阅格式没有模板")
	ErrTemplateInvalid = errors.New("模板内容有误")
	ErrTemplateTooLong = errors.New("模板不能超过 64 KB")
)

// 默认模板参考 Xboard：内网和国内直连，其余走代理。
// sing-box 遇到未知字段会拒绝整份配置，模板只能使用 1.12 已有的字段。
// 节点地址是域名时要用国内 DNS 直接解析，否则要先连上节点才能解析节点自己的地址：
// Clash 为 proxy-server-nameserver，sing-box 为 default_domain_resolver
var (
	//go:embed templates/clash.yaml
	clashTemplate string
	//go:embed templates/sing-box.json
	singBoxTemplate string
)

// SubscriptionTemplate 是一种订阅格式的模板，生成订阅时把用户的节点填进去
type SubscriptionTemplate struct {
	Format           SubscriptionFormat `json:"format"`
	Content          string             `json:"content"`
	SubscriptionName string             `json:"subscription_name"`
}

func newSubscriptionTemplate(f SubscriptionFormat) (*SubscriptionTemplate, error) {
	switch f {
	case FormatClash, FormatStash:
		return &SubscriptionTemplate{Format: f, Content: clashTemplate}, nil
	case FormatSingBox:
		return &SubscriptionTemplate{Format: f, Content: singBoxTemplate}, nil
	case FormatLinks:
		return nil, ErrTemplateFormat
	default:
		return nil, ErrTemplateFormat
	}
}

func (t *SubscriptionTemplate) settingKey() string {
	return "sub_template_" + string(t.Format)
}

// encode 把节点填进模板，模板有误时返回 ErrTemplateInvalid
func (t *SubscriptionTemplate) encode(endpoints []*endpoint) ([]byte, error) {
	nodes, names := make([]object, len(endpoints)), make([]string, len(endpoints))
	for i, e := range endpoints {
		names[i] = e.Name
	}
	var body []byte
	var err error
	switch t.Format {
	case FormatClash, FormatStash:
		for i, e := range endpoints {
			nodes[i] = e.clash(t.Format == FormatStash)
		}
		body, err = t.fillClash(nodes, names)
	case FormatSingBox:
		for i, e := range endpoints {
			nodes[i] = e.singBox()
		}
		body, err = t.fillSingBox(nodes, names)
	case FormatLinks:
		return nil, ErrTemplateFormat
	default:
		return nil, ErrTemplateFormat
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTemplateInvalid, err)
	}
	return body, nil
}

// delimitedPattern 匹配 /正则/修饰符 的写法
var delimitedPattern = regexp.MustCompile(`^/(.+)/([imsu]*)$`)

// nodeFilter 按名称决定哪些节点填进分组，include 为空时不限
type nodeFilter struct {
	include, exclude []*regexp.Regexp
}

// compile 编译 delimitedPattern 的匹配结果
func (nodeFilter) compile(m []string) (*regexp.Regexp, error) {
	expr := m[1]
	// u 表示按 Unicode 匹配，Go 的正则总是如此，也不认识这个修饰符
	if flags := strings.ReplaceAll(m[2], "u", ""); flags != "" {
		expr = "(?" + flags + ")" + expr
	}
	return regexp.Compile(expr)
}

// fill 返回分组的成员：已有成员加上符合条件的节点。
// 结果为空时填入全部节点，否则客户端会因为空分组拒绝整份配置
func (f nodeFilter) fill(members, names []string) []string {
	filled := slices.Clone(members)
	for _, name := range names {
		match := func(re *regexp.Regexp) bool { return re.MatchString(name) }
		if (len(f.include) == 0 || slices.ContainsFunc(f.include, match)) && !slices.ContainsFunc(f.exclude, match) {
			filled = append(filled, name)
		}
	}
	if len(filled) == 0 {
		return names
	}
	return filled
}

// Templates 返回各格式正在使用的模板
func (s *SubscriptionService) Templates() ([]*SubscriptionTemplate, error) {
	var templates []*SubscriptionTemplate
	for _, f := range []SubscriptionFormat{FormatClash, FormatStash, FormatSingBox} {
		t, err := newSubscriptionTemplate(f)
		if err != nil {
			return nil, err
		}
		if _, err := t.load(s.db, ""); err != nil {
			return nil, err
		}
		templates = append(templates, t)
	}
	return templates, nil
}

func (t *SubscriptionTemplate) nameKey() string {
	return subscriptionNameKey + "_" + string(t.Format)
}

// load 一次读取模板和所需的名称，返回客户端使用的名称，模板字段只保留显式配置。
func (t *SubscriptionTemplate) load(db *gorm.DB, planName string) (string, error) {
	keys := []string{t.settingKey()}
	if planName == "" {
		keys = append(keys, t.nameKey(), subscriptionNameKey)
	}
	var rows []model.Setting
	if err := db.Find(&rows, keys).Error; err != nil {
		return "", err
	}
	var global string
	for _, row := range rows {
		switch row.Key {
		case t.settingKey():
			t.Content = row.Value
		case t.nameKey():
			t.SubscriptionName = row.Value
		case subscriptionNameKey:
			global = row.Value
		}
	}
	return cmp.Or(planName, t.SubscriptionName, global), nil
}

// SetTemplate 保存模板并返回正在使用的模板，内容为空时恢复默认
func (s *SubscriptionService) SetTemplate(f SubscriptionFormat, content string, name *SubscriptionName) (*SubscriptionTemplate, error) {
	t, err := newSubscriptionTemplate(f)
	if err != nil {
		return nil, err
	}
	if name != nil {
		t.SubscriptionName, err = name.normalize()
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(content) == "" || content == t.Content {
		content = ""
	} else {
		if len(content) > templateMaxLen {
			return nil, ErrTemplateTooLong
		}
		t.Content = content
		if _, err := t.encode(nil); err != nil {
			return nil, err
		}
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		save := func(key, value string) error {
			row := model.Setting{Key: key, Value: value}
			if value == "" {
				return tx.Delete(&row).Error
			}
			return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
		}
		if err := save(t.settingKey(), content); err != nil {
			return err
		}
		if name == nil {
			return s.readName(tx, t.nameKey(), &t.SubscriptionName)
		}
		return save(t.nameKey(), t.SubscriptionName)
	})
	return t, err
}
