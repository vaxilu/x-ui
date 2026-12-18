package service

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"x-ui/backend/model"
)

func TestTokenService(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_000_000, 0)}
	s := NewTokenService([]byte("secret-a"), time.Hour)
	s.now = clock.now

	user := &model.User{ID: 42, PasswordHash: "hash-a"}
	token, err := s.Issue(user)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := s.Parse(token)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := claims.UserID(); err != nil || id != 42 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if !claims.ValidFor(user) || claims.ValidFor(&model.User{ID: 42, PasswordHash: "hash-b"}) {
		t.Fatal("只有没改过密码时有效")
	}
	// 不带密码摘要的 token
	if (&LoginClaims{}).ValidFor(user) {
		t.Fatal("缺少 pwd 应拒绝")
	}

	other := NewTokenService([]byte("secret-b"), time.Hour)
	other.now = clock.now
	if _, err := other.Parse(token); err != ErrInvalidToken {
		t.Fatalf("密钥不同应拒绝: %v", err)
	}

	// none 算法和其他 HMAC 算法都不接受
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Subject:   "42",
		ExpiresAt: jwt.NewNumericDate(clock.t.Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.RegisteredClaims{
		Subject:   "42",
		ExpiresAt: jwt.NewNumericDate(clock.t.Add(time.Hour)),
	}).SignedString([]byte("secret-a"))
	noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "42"}).SignedString([]byte("secret-a"))
	for name, tok := range map[string]string{"alg=none": none, "HS512": hs512, "缺少 exp": noExp, "乱码": "abc"} {
		if _, err := s.Parse(tok); err != ErrInvalidToken {
			t.Fatalf("%s 应拒绝: %v", name, err)
		}
	}

	clock.advance(time.Hour - time.Second)
	if _, err := s.Parse(token); err != nil {
		t.Fatalf("未过期应通过: %v", err)
	}
	clock.advance(time.Second)
	if _, err := s.Parse(token); err != ErrInvalidToken {
		t.Fatalf("到期后应拒绝: %v", err)
	}
}
