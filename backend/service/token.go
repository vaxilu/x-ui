package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"x-ui/backend/model"
)

var ErrInvalidToken = errors.New("无效的 token")

// LoginClaims 是登录 JWT 的内容，subject 为用户 ID
type LoginClaims struct {
	jwt.RegisteredClaims
	// 签发时密码哈希的摘要，修改密码后之前签发的 token 随之失效
	Password string `json:"pwd"`
}

func passwordDigest(user *model.User) string {
	sum := sha256.Sum256([]byte(user.PasswordHash))
	return hex.EncodeToString(sum[:8])
}

// UserID 返回 token 对应的用户 ID
func (c *LoginClaims) UserID() (uint, error) {
	id, err := strconv.ParseUint(c.Subject, 10, 0)
	if err != nil {
		return 0, ErrInvalidToken
	}
	return uint(id), nil
}

// ValidFor 判断 token 签发后 user 是否没有改过密码
func (c *LoginClaims) ValidFor(user *model.User) bool {
	return c.Password == passwordDigest(user)
}

// TokenService 签发和校验登录 JWT（HS256）
type TokenService struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewTokenService(secret []byte, ttl time.Duration) *TokenService {
	return &TokenService{secret: secret, ttl: ttl, now: time.Now}
}

func (s *TokenService) Issue(user *model.User) (string, error) {
	now := s.now()
	claims := LoginClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(user.ID), 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		},
		Password: passwordDigest(user),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

// Parse 校验签名、算法和过期时间。是否改过密码要读取用户后用 ValidFor 判断
func (s *TokenService) Parse(token string) (*LoginClaims, error) {
	var claims LoginClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil {
		return nil, ErrInvalidToken
	}
	return &claims, nil
}
