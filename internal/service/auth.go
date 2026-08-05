// Package service 封装 TaskHub 的业务逻辑，隔离 handler 与存储层。
package service

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"taskhub/internal/model"
	"taskhub/internal/store"
)

// ErrUnauthorized 表示用户名或密码错误。
var ErrUnauthorized = errors.New("用户名或密码错误")

// AuthService 负责注册、登录与会话管理。
type AuthService struct {
	store *store.Store
}

// NewAuthService 构造认证服务。
func NewAuthService(s *store.Store) *AuthService {
	return &AuthService{store: s}
}

// hashPassword 用随机盐做 SHA-256 哈希（演示用，足够本地/内网场景）。
func hashPassword(password, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return salt + "$" + hex.EncodeToString(sum[:])
}

func verifyPassword(password, stored string) bool {
	if stored == "" {
		return false
	}
	// stored 格式为 "<salt(32 hex)>$<hash>"
	idx := strings.Index(stored, "$")
	if idx <= 0 {
		return false
	}
	salt := stored[:idx]
	expected := hashPassword(password, salt)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(stored)) == 1
}

func randomSalt() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Register 注册新用户，返回新用户 ID。
func (a *AuthService) Register(username, email, displayName, password string) (int64, error) {
	if username == "" || email == "" || password == "" {
		return 0, errors.New("用户名、邮箱、密码均不能为空")
	}
	if len(password) < 6 {
		return 0, errors.New("密码至少 6 位")
	}
	u := &model.User{
		Username:    username,
		Email:       email,
		DisplayName: displayName,
	}
	if u.DisplayName == "" {
		u.DisplayName = username
	}
	salt := randomSalt()
	hash := hashPassword(password, salt)
	return a.store.CreateUser(u, hash)
}

// Login 校验凭据，成功返回会话令牌。
func (a *AuthService) Login(username, password string) (string, *model.User, error) {
	u, err := a.store.GetUserByUsername(username)
	if err != nil {
		return "", nil, err
	}
	if u == nil || !verifyPassword(password, u.PasswordHash) {
		return "", nil, ErrUnauthorized
	}
	token, err := a.newSession(u.ID)
	if err != nil {
		return "", nil, err
	}
	return token, u, nil
}

func (a *AuthService) newSession(userID int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	session := &model.Session{
		Token:     token,
		UserID:    userID,
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
	}
	if err := a.store.CreateSession(session); err != nil {
		return "", err
	}
	return token, nil
}

// Logout 注销会话。
func (a *AuthService) Logout(token string) error {
	return a.store.DeleteSession(token)
}

// UserFromToken 根据令牌取回用户；无效或过期返回 nil。
func (a *AuthService) UserFromToken(token string) (*model.User, error) {
	if token == "" {
		return nil, nil
	}
	se, err := a.store.GetSession(token)
	if err != nil {
		return nil, err
	}
	if se == nil {
		return nil, nil
	}
	return a.store.GetUserByID(se.UserID)
}

// Authenticate 供中间件调用，返回 userID；未登录返回 0。
func (a *AuthService) Authenticate(token string) (int64, error) {
	u, err := a.UserFromToken(token)
	if err != nil || u == nil {
		return 0, err
	}
	return u.ID, nil
}

var _ = fmt.Sprintf // 保留格式化引用以防后续扩展
