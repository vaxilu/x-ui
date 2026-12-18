package proxy

import (
	"crypto/sha256"
	"encoding/base64"
)

// UserPassword 返回用户 uuid 在此加密方式下的密码。2022 加密方式要求用户密钥与服务端密钥等长，
// 取 SHA-256(uuid) 的前 N 字节做 base64；其他加密方式直接用 uuid
func (s *ShadowsocksSettings) UserPassword(uuid string) string {
	keyLen, is2022 := ss2022KeyLen[s.Method]
	if !is2022 {
		return uuid
	}
	sum := sha256.Sum256([]byte(uuid))
	return base64.StdEncoding.EncodeToString(sum[:keyLen])
}

// Is2022 判断加密方式是否属于 Shadowsocks 2022
func (s *ShadowsocksSettings) Is2022() bool {
	_, ok := ss2022KeyLen[s.Method]
	return ok
}
