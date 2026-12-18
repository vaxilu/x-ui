package proxy

import (
	"encoding/base64"
	"testing"
)

func TestShadowsocksUserPassword(t *testing.T) {
	const id = "3f2a1b4c-5d6e-4f70-8a9b-0c1d2e3f4a5b"
	if got := (&ShadowsocksSettings{Method: "aes-128-gcm"}).UserPassword(id); got != id {
		t.Fatalf("非 2022 加密方式应直接用 UUID，得到 %q", got)
	}
	for method, keyLen := range ss2022KeyLen {
		pw := (&ShadowsocksSettings{Method: method}).UserPassword(id)
		key, err := base64.StdEncoding.DecodeString(pw)
		if err != nil || len(key) != keyLen {
			t.Fatalf("%s: 期望 %d 字节密钥的 base64，得到 %q", method, keyLen, pw)
		}
	}
}
