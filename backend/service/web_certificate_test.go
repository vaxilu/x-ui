package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"x-ui/backend/model"
)

// pemPair 生成域名为 domain 的自签证书
func pemPair(t *testing.T, domain string) (certPEM, keyPEM string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{domain}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
}

func TestWebCertificate(t *testing.T) {
	db, clock := newTestDB(t), &fakeClock{t: time.Unix(1_000_000, 0)}
	web := NewWebCertificate(db, clock.now)
	settings := NewSettingService(db, web, clock.now)
	if _, err := settings.JWTSecret(); err != nil {
		t.Fatal(err)
	}
	add := func(name, domain string) *model.Certificate {
		c := &model.Certificate{Name: name, Revision: 1}
		if domain != "" {
			c.CertPEM, c.KeyPEM = pemPair(t, domain)
		}
		if err := db.Create(c).Error; err != nil {
			t.Fatal(err)
		}
		return c
	}
	expect := func(step, domain string) {
		t.Helper()
		got := ""
		if cert, err := web.GetCertificate(nil); err == nil {
			got = cert.Leaf.DNSNames[0]
		}
		if got != domain || web.Enabled() != (domain != "") {
			t.Fatalf("%s: 期望 %q，得到 %q，启用 %v", step, domain, got, web.Enabled())
		}
	}
	update := func(id uint) error {
		_, err := settings.Update(Settings{Timezone: "UTC", CertificateID: id})
		return err
	}
	a, b, pending := add("a", "a.example.com"), add("b", "b.example.com"), add("pending", "")

	expect("默认不启用", "")
	if err := update(pending.ID); err != ErrSettingCertificate {
		t.Fatalf("未签发的证书: %v", err)
	}
	if err := update(a.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := settings.Get(); err != nil || got != (Settings{Timezone: "UTC", CertificateID: a.ID}) {
		t.Fatalf("设置 %+v %v", got, err)
	}
	expect("启用后立即生效", "a.example.com")
	if err := update(b.ID); err != nil {
		t.Fatal(err)
	}
	expect("更换后立即生效", "b.example.com")

	certPEM, keyPEM := pemPair(t, "renewed.example.com")
	if err := db.Model(b).Updates(map[string]any{"cert_pem": certPEM, "key_pem": keyPEM, "revision": 2}).Error; err != nil {
		t.Fatal(err)
	}
	clock.advance(webCertificateTTL - time.Second)
	expect("续期后还在缓存时间内", "b.example.com")
	clock.advance(time.Second)
	expect("续期 1 分钟后", "renewed.example.com")

	if err := db.Migrator().RenameTable("settings", "settings_gone"); err != nil {
		t.Fatal(err)
	}
	clock.advance(webCertificateTTL)
	expect("数据库读取失败", "renewed.example.com")
	if err := db.Migrator().RenameTable("settings_gone", "settings"); err != nil {
		t.Fatal(err)
	}

	// 命令行在另一个进程里修改，运行中的面板靠缓存到期发现
	if err := NewSettingService(db, NewWebCertificate(db, clock.now), clock.now).DisableHTTPS(); err != nil {
		t.Fatal(err)
	}
	clock.advance(webCertificateTTL)
	expect("用命令关闭 1 分钟后", "")
}
