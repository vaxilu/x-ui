package service

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"slices"
	"testing"
	"time"
)

func TestNormalizeDomains(t *testing.T) {
	got, err := normalizeDomains([]string{" Example.COM ", "*.example.com", "example.com", "测试.中国"})
	if err != nil || !slices.Equal(got, Domains{"example.com", "*.example.com", "xn--0zwm56d.xn--fiqs8s"}) {
		t.Fatalf("应转小写、去重、IDN 转 punycode: %v %v", got, err)
	}
	for _, bad := range [][]string{nil, {""}, {"localhost"}, {"*.*.example.com"}, {"a.*.example.com"}, {"exa mple.com"}, {"*"}} {
		if _, err := normalizeDomains(bad); !errors.Is(err, ErrCertificateInvalid) {
			t.Errorf("%q 应被拒绝", bad)
		}
	}
	many := make([]string, maxCertDomains+1)
	for i := range many {
		many[i] = big.NewInt(int64(i)).String() + ".example.com"
	}
	if _, err := normalizeDomains(many); err == nil {
		t.Error("超过 100 个域名应被拒绝")
	}
}

func TestDomainsCovers(t *testing.T) {
	d := Domains{"example.com", "*.example.net", "192.0.2.1"}
	for name, want := range map[string]bool{
		"example.com": true, "EXAMPLE.com": true, "a.example.com": false,
		"a.example.net": true, "example.net": false, "a.b.example.net": false, ".example.net": false,
		"192.0.2.1": true,
	} {
		if d.Covers(name) != want {
			t.Errorf("Covers(%q) 应为 %v", name, want)
		}
	}
}

// selfSigned 生成一张自签证书，返回证书 PEM 和指定格式的私钥 PEM
func selfSigned(t *testing.T, dnsNames []string, ips []net.IP, keyFormat string) (string, string) {
	t.Helper()
	var key crypto.Signer
	var keyBlock *pem.Block
	switch keyFormat {
	case "ec":
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalECPrivateKey(k)
		key, keyBlock = k, &pem.Block{Type: "EC PRIVATE KEY", Bytes: der}
	case "pkcs8":
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKCS8PrivateKey(k)
		key, keyBlock = k, &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	case "pkcs1":
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		key, keyBlock = k, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		Issuer:    pkix.Name{Organization: []string{"Test CA"}},
		NotBefore: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		DNSNames: dnsNames, IPAddresses: ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(keyBlock))
}

func TestParseIssuedCert(t *testing.T) {
	for _, format := range []string{"ec", "pkcs8", "pkcs1"} {
		certPEM, keyPEM := selfSigned(t, []string{"A.example.com", "*.example.com"}, []net.IP{net.ParseIP("192.0.2.1")}, format)
		c, err := parseIssuedCert(certPEM, keyPEM)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if !slices.Equal(c.Domains, Domains{"a.example.com", "*.example.com", "192.0.2.1"}) || c.Issuer != "test" && c.Issuer != "Test CA" {
			t.Fatalf("%s: 域名或签发者不对: %+v", format, c)
		}
	}

	certPEM, _ := selfSigned(t, []string{"a.example.com"}, nil, "ec")
	_, otherKey := selfSigned(t, []string{"a.example.com"}, nil, "ec")
	if _, err := parseIssuedCert(certPEM, otherKey); !errors.Is(err, ErrCertificateInvalid) {
		t.Error("证书与私钥不匹配应被拒绝")
	}
	noSAN, noSANKey := selfSigned(t, nil, nil, "ec")
	if _, err := parseIssuedCert(noSAN, noSANKey); !errors.Is(err, ErrCertificateInvalid) {
		t.Error("没有 SAN 的证书应被拒绝")
	}
	if _, err := parseIssuedCert("garbage", "garbage"); !errors.Is(err, ErrCertificateInvalid) {
		t.Error("无法解析的 PEM 应被拒绝")
	}
}

func TestCertRetryDelay(t *testing.T) {
	for fails, want := range map[uint]time.Duration{1: time.Hour, 2: 2 * time.Hour, 3: 4 * time.Hour, 5: 16 * time.Hour, 6: 24 * time.Hour, 60: 24 * time.Hour} {
		if got := certRetryDelay(fails); got != want {
			t.Errorf("第 %d 次失败后应等 %v，得到 %v", fails, want, got)
		}
	}
}

func TestDNSAccountInputNormalize(t *testing.T) {
	in := DNSAccountInput{Name: " a ", Provider: AliDNS, Credentials: map[string]string{"access_key_id": " id ", "access_key_secret": "", "unknown": "x"}}
	if _, err := in.normalize(nil); !errors.Is(err, ErrDNSAccountInvalid) {
		t.Fatal("新建时敏感字段必填")
	}
	out, err := in.normalize(map[string]string{"access_key_secret": "old"})
	if err != nil || out.Name != "a" || len(out.Credentials) != 2 || out.Credentials["access_key_id"] != "id" || out.Credentials["access_key_secret"] != "old" {
		t.Fatalf("修改时空的敏感字段应保持原值、丢弃未知字段: %+v %v", out, err)
	}
	if _, err := (DNSAccountInput{Name: "a", Provider: "unknown"}).normalize(nil); !errors.Is(err, ErrDNSAccountInvalid) {
		t.Fatal("未知服务商应被拒绝")
	}
	opt := DNSAccountInput{Name: "a", Provider: Namecheap, Credentials: map[string]string{"api_user": "u", "api_key": "k"}}
	if out, err := opt.normalize(nil); err != nil || len(out.Credentials) != 2 {
		t.Fatalf("可空字段可以不填: %+v %v", out, err)
	}
}
