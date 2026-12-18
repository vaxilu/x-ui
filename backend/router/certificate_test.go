package router

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

type certResp struct {
	ID           uint     `json:"id"`
	Source       string   `json:"source"`
	Domains      []string `json:"domains"`
	Status       string   `json:"status"`
	Issuer       string   `json:"issuer"`
	InboundCount int64    `json:"inbound_count"`
}

// uploadBody 生成覆盖 dnsNames 的自签证书，返回上传证书的请求体
func uploadBody(t *testing.T, name string, dnsNames ...string) string {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now()
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(90 * 24 * time.Hour), DNSNames: dnsNames}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	body, _ := json.Marshal(map[string]string{
		"name": name, "source": "upload",
		"cert_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		"key_pem":  string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})),
	})
	return string(body)
}

func tlsInboundBody(port int, certID uint, serverName string) string {
	return fmt.Sprintf(`{"port":%d,"enabled":true,"protocol":"trojan","core":"xray","transport":{"type":"tcp"},
		"security":{"type":"tls","tls":{"certificate_id":%d,"server_name":%q}},"settings":{}}`, port, certID, serverName)
}

func TestDNSAccounts(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	providers := decode[[]struct {
		ID string `json:"id"`
	}](t, do(r, "GET", "/api/dns/providers", "", h).Body.Bytes())
	if len(providers) != 8 || providers[0].ID != "cloudflare" {
		t.Fatalf("服务商列表: %+v", providers)
	}

	if w := do(r, "POST", "/api/dns/accounts", `{"name":"ali","provider":"alidns","credentials":{"access_key_id":"id"}}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("缺少必填字段: 期望 400，得到 %d", w.Code)
	}
	w := do(r, "POST", "/api/dns/accounts", `{"name":"ali","provider":"alidns","credentials":{"access_key_id":"id","access_key_secret":"s3cret"}}`, h)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "s3cret") {
		t.Fatalf("新建账号: %d %s", w.Code, w.Body)
	}
	type accountResp struct {
		ID          uint              `json:"id"`
		Credentials map[string]string `json:"credentials"`
		Configured  []string          `json:"configured"`
	}
	acc := decode[accountResp](t, w.Body.Bytes())
	if acc.Credentials["access_key_id"] != "id" || len(acc.Configured) != 1 || acc.Configured[0] != "access_key_secret" {
		t.Fatalf("返回的凭据: %+v", acc)
	}
	if w := do(r, "POST", "/api/dns/accounts", `{"name":"ali","provider":"cloudflare","credentials":{"api_token":"t"}}`, h); w.Code != http.StatusConflict {
		t.Fatalf("重名: 期望 409，得到 %d", w.Code)
	}

	// 修改时敏感字段留空保持原值；服务商不能改
	path := fmt.Sprintf("/api/dns/accounts/%d", acc.ID)
	if w := do(r, "PUT", path, `{"name":"ali2","provider":"alidns","credentials":{"access_key_id":"id2","access_key_secret":""}}`, h); w.Code != http.StatusOK {
		t.Fatalf("修改账号: %d %s", w.Code, w.Body)
	}
	if w := do(r, "PUT", path, `{"name":"ali2","provider":"cloudflare","credentials":{"api_token":"t"}}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("改服务商: 期望 400，得到 %d", w.Code)
	}
	list := decode[[]accountResp](t, do(r, "GET", "/api/dns/accounts", "", h).Body.Bytes())
	if len(list) != 1 || list[0].Credentials["access_key_id"] != "id2" || len(list[0].Configured) != 1 {
		t.Fatalf("修改后的账号: %+v", list)
	}

	// 被证书引用的账号不能删除
	cert := decode[certResp](t, do(r, "POST", "/api/certificates", fmt.Sprintf(`{"name":"c","source":"acme","domains":["*.Example.com"],"dns_account_id":%d,"auto_renew":true}`, acc.ID), h).Body.Bytes())
	if cert.ID == 0 || cert.Status != "pending" || cert.Domains[0] != "*.example.com" {
		t.Fatalf("新建自动申请的证书: %+v", cert)
	}
	if w := do(r, "DELETE", path, "", h); w.Code != http.StatusConflict {
		t.Fatalf("删除被引用的账号: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "POST", fmt.Sprintf("/api/certificates/%d/renew", cert.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("立即续期: %d %s", w.Code, w.Body)
	}
	do(r, "DELETE", fmt.Sprintf("/api/certificates/%d", cert.ID), "", h)
	if w := do(r, "DELETE", path, "", h); w.Code != http.StatusOK {
		t.Fatalf("删除账号: %d %s", w.Code, w.Body)
	}
}

func TestCertificatesAndInbounds(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	if w := do(r, "POST", "/api/certificates", uploadBody(t, "bad"), h); w.Code != http.StatusBadRequest {
		t.Fatalf("没有 SAN 的证书: 期望 400，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/certificates", `{"name":"x","source":"acme","domains":["a.example.com"],"dns_account_id":99}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("DNS 账号不存在: 期望 400，得到 %d", w.Code)
	}
	w := do(r, "POST", "/api/certificates", uploadBody(t, "wild", "*.example.com", "example.com"), h)
	cert := decode[certResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || cert.Source != "upload" || cert.Status != "valid" || len(cert.Domains) != 2 || strings.Contains(w.Body.String(), "PRIVATE KEY") {
		t.Fatalf("上传证书: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", fmt.Sprintf("/api/certificates/%d/renew", cert.ID), "", h); w.Code != http.StatusBadRequest {
		t.Fatalf("上传的证书不能续期: 期望 400，得到 %d", w.Code)
	}

	node := decode[nodeResp](t, do(r, "POST", "/api/nodes", `{"name":"n","address":"x"}`, h).Body.Bytes())
	inbounds := fmt.Sprintf("/api/nodes/%d/inbounds", node.ID)
	for _, c := range []struct {
		body string
		code int
	}{
		{tlsInboundBody(443, 99, "a.example.com"), http.StatusBadRequest},
		{tlsInboundBody(443, cert.ID, "a.b.example.com"), http.StatusBadRequest},
		{tlsInboundBody(443, cert.ID, "A.example.com"), http.StatusOK},
		{tlsInboundBody(444, cert.ID, "example.com"), http.StatusOK},
	} {
		if w := do(r, "POST", inbounds, c.body, h); w.Code != c.code {
			t.Fatalf("%s: 期望 %d，得到 %d %s", c.body, c.code, w.Code, w.Body)
		}
	}
	list := decode[[]certResp](t, do(r, "GET", "/api/certificates", "", h).Body.Bytes())
	if len(list) != 1 || list[0].InboundCount != 2 {
		t.Fatalf("证书的入站数: %+v", list)
	}

	certPath := fmt.Sprintf("/api/certificates/%d", cert.ID)
	if w := do(r, "DELETE", certPath, "", h); w.Code != http.StatusConflict {
		t.Fatalf("删除被引用的证书: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "PUT", certPath, uploadBody(t, "wild", "*.example.com"), h); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("新证书不覆盖 example.com: 期望 422，得到 %d %s", w.Code, w.Body)
	}
	if w := do(r, "PUT", certPath, `{"name":"renamed","source":"upload"}`, h); w.Code != http.StatusOK || decode[certResp](t, w.Body.Bytes()).Domains[1] != "example.com" {
		t.Fatalf("只改名称应保留证书: %d %s", w.Code, w.Body)
	}
}
