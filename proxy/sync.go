package proxy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
)

// NodeConfig 是一个节点上由一个内核运行的全部内容，由面板生成
type NodeConfig struct {
	Inbounds     []NodeInbound `json:"inbounds"`
	Certificates []Certificate `json:"certificates"`
	// 每个用户可以使用全部入站
	Users []NodeUser `json:"users"`
}

type NodeInbound struct {
	ID uint `json:"id"`
	Inbound
}

// Certificate 的两个 PEM 为空表示证书还没有签发
type Certificate struct {
	ID      uint   `json:"id"`
	CertPEM string `json:"cert_pem"`
	KeyPEM  string `json:"key_pem"`
}

// NodeUser 的 SpeedMbps、DeviceLimit 为 0 表示不限
type NodeUser struct {
	ID          uint   `json:"id"`
	UUID        string `json:"uuid"`
	SpeedMbps   uint   `json:"speed_mbps"`
	DeviceLimit uint   `json:"device_limit"`
}

// Key 标识一个用户的一份凭据：重置凭据后 Key 随之变化，用旧凭据建立的连接因此不再被认可。
// 只含 UUID 的摘要，可以出现在日志里
func (u NodeUser) Key() string {
	sum := sha256.Sum256([]byte(u.UUID))
	return fmt.Sprintf("%d-%x", u.ID, sum[:8])
}

// Revision 是配置内容的摘要，内容相同则相同
func (c NodeConfig) Revision() (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// UserTraffic 是一个用户的流量增量，单位字节
type UserTraffic struct {
	UserID uint  `json:"user_id"`
	Up     int64 `json:"up"`
	Down   int64 `json:"down"`
}

// UserOnline 是一个用户的在线来源 IP
type UserOnline struct {
	UserID uint         `json:"user_id"`
	IPs    []netip.Addr `json:"ips"`
}

type InboundError struct {
	InboundID uint   `json:"inbound_id"`
	Msg       string `json:"msg"`
}

// SyncRequest 是内核每次同步上报的内容
type SyncRequest struct {
	Version string `json:"version"`
	// 正在运行的配置，还没有配置时为空
	Revision string `json:"revision"`
	// Traffic 的编号，重发时不变，面板据此去重；没有流量时为空
	Batch   string         `json:"batch"`
	Traffic []UserTraffic  `json:"traffic"`
	Online  []UserOnline   `json:"online"`
	Errors  []InboundError `json:"errors"`
}

type SyncResponse struct {
	Revision string `json:"revision"`
	// nil 表示与请求中的 Revision 相同，不需要改动
	Config *NodeConfig `json:"config"`
	// 有设备数限制的用户在其他节点和其他内核上的在线 IP
	Online []UserOnline `json:"online"`
}
