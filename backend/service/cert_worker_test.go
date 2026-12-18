package service

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"testing"
	"time"

	"x-ui/backend/model"
)

type fakeIssuer struct {
	issue   func(req IssueRequest) (IssuedPEM, error)
	renewAt func() (time.Time, error)
	reqs    []IssueRequest
}

func (f *fakeIssuer) Issue(req IssueRequest) (IssuedPEM, error) {
	f.reqs = append(f.reqs, req)
	return f.issue(req)
}

func (f *fakeIssuer) RenewAt(*x509.Certificate, time.Time) (time.Time, error) {
	return f.renewAt()
}

func TestCertWorker(t *testing.T) {
	db := newTestDB(t)
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	issuer := &fakeIssuer{renewAt: func() (time.Time, error) { return time.Time{}, errors.New("no ARI") }}
	worker := NewCertWorker(db, issuer, clock)
	certs := NewCertificateService(db, worker, clock)
	accounts := NewDNSAccountService(db)
	ctx := context.Background()

	account, err := accounts.Create(DNSAccountInput{Name: "cf", Provider: Cloudflare, Credentials: map[string]string{"api_token": "t"}})
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := selfSigned(t, []string{"a.example.com", "example.com"}, []net.IP{}, "ec")
	var issuingSeen bool
	issuer.issue = func(IssueRequest) (IssuedPEM, error) {
		issuingSeen = worker.Issuing(1)
		return IssuedPEM{CertPEM: certPEM, KeyPEM: keyPEM}, nil
	}
	in := CertificateInput{Name: "c", Source: CertACME, Domains: []string{"example.com", "a.example.com"}, DNSAccountID: account.ID, AutoRenew: true}
	created, err := certs.Create(in)
	if err != nil || created.Status != CertPending || created.KeyType != KeyEC256 {
		t.Fatalf("新建自动申请的证书: %+v %v", created, err)
	}

	// 首次签发：ARI 不可用时按 1/3 有效期续期，域名保持申请时的顺序
	worker.runDue(ctx)
	// 每次读到新的变量里：复用同一个结构体时，GORM 不会把 NULL 列重置为 nil
	load := func() model.Certificate {
		var r model.Certificate
		if err := db.First(&r, created.ID).Error; err != nil {
			t.Fatal(err)
		}
		return r
	}
	row := load()
	fallback := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	if row.CertPEM != certPEM || row.Revision != 1 || row.NextAttemptAt == nil || !row.NextAttemptAt.Equal(fallback) ||
		row.Domains != `["example.com","a.example.com"]` || !issuingSeen || worker.Issuing(created.ID) {
		t.Fatalf("签发后的字段: next=%v rev=%d domains=%s issuing=%v", row.NextAttemptAt, row.Revision, row.Domains, issuingSeen)
	}
	if r := issuer.reqs[0]; r.Provider != Cloudflare || r.Credentials["api_token"] != "t" || r.Replaces != nil || r.KeyType != KeyEC256 {
		t.Fatalf("申请参数: %+v", r)
	}

	// 未到续期时间不处理；到期后续期，带上旧证书，并采用 ARI 建议的时间
	worker.runDue(ctx)
	if len(issuer.reqs) != 1 {
		t.Fatal("未到期不应再次申请")
	}
	now = fallback
	ari := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
	issuer.renewAt = func() (time.Time, error) { return ari, nil }
	worker.runDue(ctx)
	row = load()
	if len(issuer.reqs) != 2 || issuer.reqs[1].Replaces == nil || row.Revision != 2 || !row.NextAttemptAt.Equal(ari) {
		t.Fatalf("续期: reqs=%d next=%v rev=%d", len(issuer.reqs), row.NextAttemptAt, row.Revision)
	}

	// 失败时记录原因，间隔按连续失败次数翻倍
	now = ari
	issuer.issue = func(IssueRequest) (IssuedPEM, error) { return IssuedPEM{}, errors.New("dns error") }
	worker.runDue(ctx)
	row = load()
	if row.FailCount != 1 || row.LastError != "dns error" || !row.NextAttemptAt.Equal(ari.Add(time.Hour)) || row.CertPEM != certPEM {
		t.Fatalf("第一次失败: %+v", row)
	}
	now = ari.Add(time.Hour)
	worker.runDue(ctx)
	row = load()
	if row.FailCount != 2 || !row.NextAttemptAt.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("第二次失败: fail=%d next=%v", row.FailCount, row.NextAttemptAt)
	}

	// 关闭自动续期后失败不再重试
	in.AutoRenew = false
	if _, err := certs.Update(created.ID, in); err != nil {
		t.Fatal(err)
	}
	if _, err := certs.Renew(created.ID); err != nil {
		t.Fatal(err)
	}
	worker.runDue(ctx)
	row = load()
	if row.NextAttemptAt != nil || row.FailCount != 3 {
		t.Fatalf("关闭自动续期后失败: next=%v fail=%d", row.NextAttemptAt, row.FailCount)
	}

	// 申请期间改了域名：丢弃本次结果，按新域名立即重新申请；
	// ARI 时间和 1/3 有效期都已过去时，下次续期不早于 1 小时后
	in.AutoRenew = true
	if _, err := certs.Update(created.ID, in); err != nil {
		t.Fatal(err)
	}
	if _, err := certs.Renew(created.ID); err != nil {
		t.Fatal(err)
	}
	issuer.reqs = nil
	issuer.issue = func(req IssueRequest) (IssuedPEM, error) {
		if len(issuer.reqs) == 1 {
			changed := in
			changed.Domains = []string{"b.example.com"}
			if _, err := certs.Update(created.ID, changed); err != nil {
				t.Fatal(err)
			}
		}
		return IssuedPEM{CertPEM: certPEM, KeyPEM: keyPEM}, nil
	}
	worker.runDue(ctx)
	row = load()
	if len(issuer.reqs) != 2 || issuer.reqs[1].Domains[0] != "b.example.com" || row.Domains != `["b.example.com"]` || row.Revision != 3 || row.FailCount != 0 ||
		!row.NextAttemptAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("申请期间改域名: reqs=%d domains=%s rev=%d", len(issuer.reqs), row.Domains, row.Revision)
	}
}
