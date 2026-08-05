package service

import (
	"path/filepath"
	"testing"

	"taskhub/internal/store"
)

func newTestAuth(t *testing.T) (*AuthService, *TaskService) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.New(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return NewAuthService(st), NewTaskService(st)
}

func TestRegisterAndLogin(t *testing.T) {
	auth, _ := newTestAuth(t)

	uid, err := auth.Register("alice", "alice@example.com", "Alice", "secret123")
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if uid == 0 {
		t.Fatal("注册应返回非零 ID")
	}

	token, u, err := auth.Login("alice", "secret123")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if token == "" || u == nil || u.Username != "alice" {
		t.Fatalf("登录返回异常: token=%q user=%+v", token, u)
	}

	// 错误密码
	if _, _, err := auth.Login("alice", "wrong"); err != ErrUnauthorized {
		t.Fatalf("错误密码应返回 ErrUnauthorized，实际 %v", err)
	}

	// 会话可解析
	id, err := auth.Authenticate(token)
	if err != nil || id != uid {
		t.Fatalf("Authenticate 应返回 %d，实际 %d err=%v", uid, id, err)
	}
}

func TestShortPasswordRejected(t *testing.T) {
	auth, _ := newTestAuth(t)
	if _, err := auth.Register("bob", "bob@x.com", "Bob", "123"); err == nil {
		t.Fatal("短密码应被拒绝")
	}
}
