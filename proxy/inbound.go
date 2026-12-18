package proxy

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxFieldLen = 255

// Inbound 是与内核无关的入站配置；Settings 的结构由 Protocol 决定
type Inbound struct {
	Port      uint16          `json:"port"`
	Listen    string          `json:"listen"`
	Protocol  Protocol        `json:"protocol"`
	Core      Core            `json:"core"`
	Transport Transport       `json:"transport"`
	Security  Security        `json:"security"`
	Settings  json.RawMessage `json:"settings"`
}

type Transport struct {
	Type        TransportType `json:"type"`
	Path        string        `json:"path,omitempty"`
	Host        string        `json:"host,omitempty"`
	ServiceName string        `json:"service_name,omitempty"`
	Mode        string        `json:"mode,omitempty"`
}

type Security struct {
	Type    SecurityType `json:"type"`
	TLS     *TLS         `json:"tls,omitempty"`
	Reality *Reality     `json:"reality,omitempty"`
}

// TLS 引用面板证书管理中的证书；证书是否存在、是否覆盖 ServerName 由面板检查
type TLS struct {
	CertificateID uint     `json:"certificate_id"`
	ServerName    string   `json:"server_name"`
	ALPN          []string `json:"alpn,omitempty"`
}

type Reality struct {
	Target      string   `json:"target"`
	ServerNames []string `json:"server_names"`
	PrivateKey  string   `json:"private_key"`
	ShortIDs    []string `json:"short_ids"`
}

type VLESSSettings struct {
	Flow string `json:"flow"`
}

type ShadowsocksSettings struct {
	Method   string `json:"method"`
	Password string `json:"password"`
}

type emptySettings struct{}

// Error 是配置校验错误，Field 为出错字段的 JSON 路径
type Error struct {
	Field string
	Msg   string
}

func (e *Error) Error() string {
	return e.Field + ": " + e.Msg
}

func fieldErr(field, format string, args ...any) error {
	return &Error{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// Normalize 校验入站配置，并把它整理成规范形式：去掉首尾空白、丢弃与当前类型无关的字段、
// Settings 重新编码为对应协议的结构。返回的错误为 *Error。
func (in *Inbound) Normalize() error {
	if in.Port == 0 {
		return fieldErr("port", "端口应为 1～65535")
	}
	in.Listen = strings.TrimSpace(in.Listen)
	if in.Listen != "" {
		if _, err := netip.ParseAddr(in.Listen); err != nil {
			return fieldErr("listen", "监听地址应为空或 IP")
		}
	}
	if !slices.Contains(Protocols, in.Protocol) {
		return fieldErr("protocol", "不支持的协议")
	}
	support, ok := Lookup(in.Protocol, in.Core)
	if !ok {
		return fieldErr("core", "该内核不支持此协议")
	}
	if err := in.Transport.normalize(support); err != nil {
		return err
	}
	if err := in.Security.normalize(support); err != nil {
		return err
	}
	if in.Security.Type == SecurityReality && !in.Transport.Type.allowsReality() {
		return fieldErr("security.type", "此传输方式不支持 REALITY")
	}
	return in.normalizeSettings(support)
}

func (t *Transport) normalize(support Support) error {
	if !slices.Contains(support.Transports, t.Type) {
		return fieldErr("transport.type", "该内核不支持此传输方式")
	}
	out := Transport{Type: t.Type}
	var err error
	switch t.Type {
	case TCP:
	case WebSocket, HTTPUpgrade:
		out.Path, out.Host, err = t.pathHost()
	case XHTTP:
		out.Path, out.Host, err = t.pathHost()
		out.Mode = strings.TrimSpace(t.Mode)
		if out.Mode == "" {
			out.Mode = xhttpModes[0]
		}
		if err == nil && !slices.Contains(xhttpModes, out.Mode) {
			err = fieldErr("transport.mode", "不支持的模式")
		}
	case GRPC:
		out.ServiceName = strings.TrimSpace(t.ServiceName)
		if out.ServiceName == "" || utf8.RuneCountInString(out.ServiceName) > maxFieldLen || strings.ContainsAny(out.ServiceName, " \t/") {
			err = fieldErr("transport.service_name", "服务名不能为空，且不能包含空白或 /")
		}
	}
	if err != nil {
		return err
	}
	*t = out
	return nil
}

func (t *Transport) pathHost() (string, string, error) {
	path, host := strings.TrimSpace(t.Path), strings.TrimSpace(t.Host)
	if !strings.HasPrefix(path, "/") || len(path) > maxFieldLen || strings.ContainsAny(path, " \t") {
		return "", "", fieldErr("transport.path", "路径应以 / 开头，且不能包含空白")
	}
	if host != "" && !validHost(host) {
		return "", "", fieldErr("transport.host", "域名格式不正确")
	}
	return path, host, nil
}

func (s *Security) normalize(support Support) error {
	if !slices.Contains(support.Securities, s.Type) {
		return fieldErr("security.type", "不支持此安全层")
	}
	out := Security{Type: s.Type}
	switch s.Type {
	case SecurityNone:
	case SecurityTLS:
		if s.TLS == nil {
			return fieldErr("security.tls", "缺少 TLS 配置")
		}
		tls := *s.TLS
		if err := tls.normalize(); err != nil {
			return err
		}
		out.TLS = &tls
	case SecurityReality:
		if s.Reality == nil {
			return fieldErr("security.reality", "缺少 REALITY 配置")
		}
		r := *s.Reality
		if err := r.normalize(); err != nil {
			return err
		}
		out.Reality = &r
	}
	*s = out
	return nil
}

func (t *TLS) normalize() error {
	if t.CertificateID == 0 {
		return fieldErr("security.tls.certificate_id", "请选择证书")
	}
	t.ServerName = strings.ToLower(strings.TrimSpace(t.ServerName))
	if !validHost(t.ServerName) {
		return fieldErr("security.tls.server_name", "域名格式不正确")
	}
	alpn := []string{}
	for _, a := range t.ALPN {
		if !slices.Contains(tlsALPNs, a) {
			return fieldErr("security.tls.alpn", "不支持的 ALPN：%s", a)
		}
		if !slices.Contains(alpn, a) {
			alpn = append(alpn, a)
		}
	}
	t.ALPN = alpn
	if len(t.ALPN) == 0 {
		t.ALPN = nil
	}
	return nil
}

func (r *Reality) normalize() error {
	r.Target = strings.TrimSpace(r.Target)
	host, port, err := net.SplitHostPort(r.Target)
	if n, perr := strconv.ParseUint(port, 10, 16); err != nil || perr != nil || n == 0 || !validHost(host) {
		return fieldErr("security.reality.target", "应为 域名:端口")
	}
	if len(r.ServerNames) == 0 {
		return fieldErr("security.reality.server_names", "至少填写一个")
	}
	for i, name := range r.ServerNames {
		r.ServerNames[i] = strings.TrimSpace(name)
		if !validHost(r.ServerNames[i]) {
			return fieldErr("security.reality.server_names", "域名格式不正确：%s", name)
		}
	}
	r.PrivateKey = strings.TrimSpace(r.PrivateKey)
	if _, err := r.PublicKey(); err != nil {
		return fieldErr("security.reality.private_key", "私钥格式不正确")
	}
	if len(r.ShortIDs) == 0 {
		return fieldErr("security.reality.short_ids", "至少填写一个")
	}
	for i, id := range r.ShortIDs {
		id = strings.ToLower(strings.TrimSpace(id))
		if _, err := hex.DecodeString(id); err != nil || len(id) > 16 {
			return fieldErr("security.reality.short_ids", "应为 0～16 位偶数长度的十六进制：%s", r.ShortIDs[i])
		}
		r.ShortIDs[i] = id
	}
	return nil
}

func (in *Inbound) normalizeSettings(support Support) error {
	var out any
	var err error
	switch in.Protocol {
	case VLESS:
		out, err = decodeSettings(in.Settings, func(s *VLESSSettings) error { return s.validate(in, support) })
	case Shadowsocks:
		out, err = decodeSettings(in.Settings, func(s *ShadowsocksSettings) error { return s.validate(support) })
	case VMess, Trojan:
		out, err = decodeSettings(in.Settings, func(*emptySettings) error { return nil })
	}
	if err != nil {
		return err
	}
	in.Settings, err = json.Marshal(out)
	return err
}

// decodeSettings 按协议的结构解码 settings，未知字段忽略，空值按 {} 处理
func decodeSettings[T any](raw json.RawMessage, validate func(*T) error) (*T, error) {
	v := new(T)
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, v); err != nil {
			return nil, fieldErr("settings", "格式不正确")
		}
	}
	if err := validate(v); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *VLESSSettings) validate(in *Inbound, support Support) error {
	if !slices.Contains(support.Options.Flows, s.Flow) {
		return fieldErr("settings.flow", "该内核不支持此流控")
	}
	if s.Flow == FlowVision && (in.Transport.Type != TCP || in.Security.Type == SecurityNone) {
		return fieldErr("settings.flow", "此流控需要 TCP 传输，并启用 TLS 或 REALITY")
	}
	return nil
}

func (s *ShadowsocksSettings) validate(support Support) error {
	if !slices.Contains(support.Options.Methods, s.Method) {
		return fieldErr("settings.method", "该内核不支持此加密方式")
	}
	keyLen, is2022 := ss2022KeyLen[s.Method]
	if !is2022 {
		if s.Password != "" {
			return fieldErr("settings.password", "此加密方式不需要服务端密钥")
		}
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(s.Password)
	if err != nil || len(key) != keyLen {
		return fieldErr("settings.password", "应为 %d 字节密钥的 base64 编码", keyLen)
	}
	return nil
}

// validHost 检查域名或 IP：非空、不超长、不含空白和 / : 等分隔符
func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return host != "" && len(host) <= 253 && !strings.ContainsAny(host, " \t/:@?#")
}
