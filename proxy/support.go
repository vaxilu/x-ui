package proxy

import "slices"

// Options 是协议特有、且随内核变化的可选值；不适用的字段为空
type Options struct {
	Flows   []string `json:"flows,omitempty"`
	Methods []string `json:"methods,omitempty"`
}

// Support 是一个（协议，内核）组合可用的配置取值
type Support struct {
	Protocol   Protocol        `json:"protocol"`
	Core       Core            `json:"core"`
	Transports []TransportType `json:"transports"`
	Securities []SecurityType  `json:"securities"`
	Options    Options         `json:"options"`
}

// Capabilities 是完整的支持矩阵，Matrix 里没有的组合即不支持
type Capabilities struct {
	Protocols []Protocol `json:"protocols"`
	Cores     []Core     `json:"cores"`
	Matrix    []Support  `json:"matrix"`
}

var matrix = buildMatrix()

func buildMatrix() []Support {
	var m []Support
	for _, p := range Protocols {
		for _, c := range Cores {
			m = append(m, newSupport(p, c))
		}
	}
	return m
}

func GetCapabilities() Capabilities {
	return Capabilities{Protocols: Protocols, Cores: Cores, Matrix: matrix}
}

// Lookup 返回（协议，内核）组合的可用取值，不支持时 ok 为 false
func Lookup(p Protocol, c Core) (Support, bool) {
	i := slices.IndexFunc(matrix, func(s Support) bool { return s.Protocol == p && s.Core == c })
	if i < 0 {
		return Support{}, false
	}
	return matrix[i], true
}

func newSupport(p Protocol, c Core) Support {
	s := Support{Protocol: p, Core: c, Transports: c.transports(), Securities: p.securities(c)}
	switch p {
	case VLESS:
		s.Options.Flows = []string{FlowNone}
		if c.supportsVision() {
			s.Options.Flows = append(s.Options.Flows, FlowVision)
		}
	case Shadowsocks:
		s.Options.Methods = slices.Clone(ssAEADMethods)
		if c.supportsSS2022() {
			s.Options.Methods = append(s.Options.Methods, ss2022Methods...)
		}
	case VMess, Trojan:
	}
	return s
}

func (p Protocol) securities(c Core) []SecurityType {
	switch p {
	case VLESS:
		if c.supportsReality() {
			return []SecurityType{SecurityNone, SecurityTLS, SecurityReality}
		}
		return []SecurityType{SecurityNone, SecurityTLS}
	case VMess, Trojan, Shadowsocks:
		return []SecurityType{SecurityNone, SecurityTLS}
	}
	return nil
}

func (c Core) transports() []TransportType {
	switch c {
	case Xray:
		return []TransportType{TCP, WebSocket, GRPC, HTTPUpgrade, XHTTP}
	}
	return nil
}

func (c Core) supportsReality() bool {
	switch c {
	case Xray:
		return true
	}
	return false
}

func (c Core) supportsVision() bool {
	switch c {
	case Xray:
		return true
	}
	return false
}

func (c Core) supportsSS2022() bool {
	switch c {
	case Xray:
		return true
	}
	return false
}
