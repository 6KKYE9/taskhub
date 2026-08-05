package store

import (
	"path/filepath"
	"testing"
	"time"

	"taskhub/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := New(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	// 插入一个测试用户（id=1），供外键引用
	_, err = s.DB().Exec(
		`INSERT INTO users (username, email, password_hash, display_name, created_at) VALUES ('tester','t@x.com','x','测试员', datetime('now'))`)
	if err != nil {
		t.Fatalf("插入测试用户失败: %v", err)
	}
	return s
}

func TestBoardAndTaskCRUD(t *testing.T) {
	s := newTestStore(t)

	bid, err := s.CreateBoard(&model.Board{OwnerID: 1, Name: "测试看板", Color: "#fff"})
	if err != nil {
		t.Fatalf("创建看板失败: %v", err)
	}
	boards, err := s.ListBoardsByOwner(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(boards) != 1 || boards[0].ID != bid {
		t.Fatalf("看板列表不符合预期: %+v", boards)
	}

	tid, err := s.CreateTask(&model.Task{BoardID: bid, Title: "写测试", Status: model.StatusTodo, Priority: 2})
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	tasks, err := s.ListTasksByBoard(bid, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != tid {
		t.Fatalf("任务列表不符合预期: %+v", tasks)
	}

	tasks, err = s.ListTasksByBoard(bid, "done")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 0 {
		t.Fatalf("状态过滤应返回 0 条，实际 %d", len(tasks))
	}

	task, _ := s.GetTask(tid)
	task.Status = model.StatusDone
	if err := s.UpdateTask(task); err != nil {
		t.Fatal(err)
	}
	tasks, _ = s.ListTasksByBoard(bid, "done")
	if len(tasks) != 1 {
		t.Fatalf("更新状态后应查到 1 条 done，实际 %d", len(tasks))
	}

	if err := s.DeleteTask(tid); err != nil {
		t.Fatal(err)
	}
	tasks, _ = s.ListTasksByBoard(bid, "")
	if len(tasks) != 0 {
		t.Fatalf("删除后应为 0 条，实际 %d", len(tasks))
	}
}

func TestTagFlow(t *testing.T) {
	s := newTestStore(t)
	bid, _ := s.CreateBoard(&model.Board{OwnerID: 1, Name: "B", Color: "#fff"})
	tid, _ := s.CreateTask(&model.Task{BoardID: bid, Title: "T", Status: model.StatusTodo})
	tagID, err := s.CreateTag(&model.Tag{Name: "bug", Color: "#f00"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTagToTask(tid, tagID); err != nil {
		t.Fatal(err)
	}
	tags, err := s.ListTagsByTask(tid)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].Name != "bug" {
		t.Fatalf("标签不符合预期: %+v", tags)
	}
	tagID2, _ := s.CreateTag(&model.Tag{Name: "bug", Color: "#f00"})
	if tagID2 != tagID {
		t.Fatalf("同名标签应复用，期望 %d 实际 %d", tagID, tagID2)
	}
}

func TestSessionExpiry(t *testing.T) {
	s := newTestStore(t)
	se := &model.Session{Token: "tok", UserID: 1, ExpiresAt: time.Now().Add(time.Hour)}
	_ = s.CreateSession(se)
	got, err := s.GetSession("tok")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.UserID != 1 {
		t.Fatalf("会话应有效: %+v", got)
	}
	_ = s.DeleteSession("tok")
	got, _ = s.GetSession("tok")
	if got != nil {
		t.Fatalf("删除后会话应为 nil，实际 %+v", got)
	}
}
