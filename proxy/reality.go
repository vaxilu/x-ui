package proxy

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
)

// RealityKeyPair 是 REALITY 的 X25519 密钥对，编码与 Xray 一致（base64url 无填充）
type RealityKeyPair struct {
	PrivateKey string `json:"private_key"`
	PublicKey  string `json:"public_key"`
}

func NewRealityKeyPair() (RealityKeyPair, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return RealityKeyPair{}, err
	}
	enc := base64.RawURLEncoding
	return RealityKeyPair{PrivateKey: enc.EncodeToString(key.Bytes()), PublicKey: enc.EncodeToString(key.PublicKey().Bytes())}, nil
}

// PublicKey 由私钥推导公钥
func (r *Reality) PublicKey() (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(r.PrivateKey)
	if err != nil {
		return "", err
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}
