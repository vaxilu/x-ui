package service

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/challenge/dns01"

	"x-ui/backend/model"
)

// challtestProvider 把 DNS-01 的 TXT 记录写进 pebble-challtestsrv
type challtestProvider struct{ api string }

func (p challtestProvider) post(path string, body map[string]string) error {
	b, _ := json.Marshal(body)
	res, err := http.Post(p.api+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (p challtestProvider) Present(domain, _, keyAuth string) error {
	info := dns01.GetChallengeInfo(domain, keyAuth)
	return p.post("/set-txt", map[string]string{"host": info.FQDN, "value": info.Value})
}

func (p challtestProvider) CleanUp(domain, _, keyAuth string) error {
	return p.post("/clear-txt", map[string]string{"host": dns01.GetChallengeInfo(domain, keyAuth).FQDN})
}

// TestACMEIssuerPebble 用 Pebble 实际走一遍注册、签发和续期。需要先启动：
//
//	pebble-challtestsrv -defaultIPv4 127.0.0.1 -defaultIPv6 ""
//	PEBBLE_VA_NOSLEEP=1 pebble -config test/config/pebble-config.json -dnsserver 127.0.0.1:8053
//
// 然后设置 XUI_PEBBLE=https://127.0.0.1:14000/dir 运行
func TestACMEIssuerPebble(t *testing.T) {
	directory := os.Getenv("XUI_PEBBLE")
	if directory == "" {
		t.Skip("未设置 XUI_PEBBLE")
	}
	db := newTestDB(t)
	issuer := NewACMEIssuer(db, directory)
	issuer.httpClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	issuer.dnsOptions = []dns01.ChallengeOption{
		dns01.AddRecursiveNameservers([]string{"127.0.0.1:8053"}),
		dns01.DisableAuthoritativeNssPropagationRequirement(),
	}
	var gotProvider DNSProviderID
	issuer.newProvider = func(id DNSProviderID, _ map[string]string) (challenge.Provider, error) {
		gotProvider = id
		return challtestProvider{api: "http://127.0.0.1:8055"}, nil
	}

	domains := Domains{"example.com", "*.example.com"}
	first, err := issuer.Issue(IssueRequest{Domains: domains, KeyType: KeyEC384, Provider: Cloudflare})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseIssuedCert(first.CertPEM, first.KeyPEM)
	if err != nil || !slices.Equal(slices.Sorted(slices.Values(parsed.Domains)), Domains{"*.example.com", "example.com"}) || gotProvider != Cloudflare {
		t.Fatalf("签发结果: %+v %v", parsed, err)
	}
	var account model.Setting
	if err := db.Where(&model.Setting{Key: acmeAccountKey}).First(&account).Error; err != nil {
		t.Fatal("账号应保存到 settings 表")
	}

	at, err := issuer.RenewAt(parsed.Leaf, time.Now())
	if err != nil || !at.After(parsed.NotBefore) || !at.Before(parsed.NotAfter) {
		t.Fatalf("ARI 续期时间: %v %v", at, err)
	}

	// 续期复用已保存的账号，并带上旧证书
	second, err := issuer.Issue(IssueRequest{Domains: domains, KeyType: KeyRSA2048, Provider: Cloudflare, Replaces: parsed.Leaf})
	if err != nil {
		t.Fatal(err)
	}
	var again model.Setting
	db.Where(&model.Setting{Key: acmeAccountKey}).First(&again)
	if again.Value != account.Value || second.KeyPEM == first.KeyPEM {
		t.Fatal("续期应复用账号并生成新私钥")
	}

	// 目录地址变化后重新注册
	issuer.directory = directory + "?changed"
	if _, err := issuer.client(); err != nil {
		t.Fatal(err)
	}
	db.Where(&model.Setting{Key: acmeAccountKey}).First(&again)
	if again.Value == account.Value {
		t.Fatal("目录地址变化后应重新注册账号")
	}
}
