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

// UpdateTask 只改标题时，不应把指派人 / 截止日期清掉（之前的部分更新 bug）
func TestUpdateKeepsUnchangedFields(t *testing.T) {
	s := newTestStore(t)
	bid, _ := s.CreateBoard(&model.Board{OwnerID: 1, Name: "B", Color: "#fff"})
	due := time.Now().Add(48 * time.Hour)
	tid, _ := s.CreateTask(&model.Task{
		BoardID: bid, Title: "T", Status: model.StatusTodo, Priority: 2, AssigneeID: 1, DueDate: &due,
	})

	// 模拟 API 只传了标题，其余字段为默认零值
	patch := &model.Task{ID: tid, Title: "改个标题", Status: model.StatusTodo, Priority: 2}
	if err := s.UpdateTask(patch); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(tid)
	if got.AssigneeID != 1 {
		t.Fatalf("更新后 assignee 应保留 1，实际 %d", got.AssigneeID)
	}
	if got.DueDate == nil {
		t.Fatalf("更新后 due_date 应保留，实际被清空")
	}
	if got.Title != "改个标题" {
		t.Fatalf("标题应更新为改个标题，实际 %q", got.Title)
	}
}

// ImportAll 中途失败时整体回滚，旧数据不能被清空（之前非原子恢复会丢数据）
func TestImportRollsBackOnError(t *testing.T) {
	s := newTestStore(t)
	bid, _ := s.CreateBoard(&model.Board{OwnerID: 1, Name: "原看板", Color: "#fff"})
	s.CreateTask(&model.Task{BoardID: bid, Title: "原任务", Status: model.StatusTodo})

	// users 里塞了两条 username 相同的记录，UNIQUE 约束会触发报错并整体回滚
	bad := map[string]interface{}{
		"users": map[string]interface{}{
			"columns": []interface{}{"id", "username", "email", "password_hash", "display_name", "created_at"},
			"rows": []interface{}{
				[]interface{}{1, "tester", "t@x.com", "x", "测试员", "2026-01-01 00:00:00"},
				[]interface{}{2, "tester", "t2@x.com", "y", "测试员2", "2026-01-01 00:00:00"},
			},
		},
		"boards":    map[string]interface{}{"columns": []interface{}{"id", "owner_id", "name", "color", "created_at"}, "rows": []interface{}{[]interface{}{1, 1, "B", "#fff", "2026-01-01 00:00:00"}}},
		"tasks":     map[string]interface{}{"columns": []interface{}{"id", "board_id", "title", "description", "status", "priority", "assignee_id", "due_date", "created_at", "updated_at"}, "rows": []interface{}{[]interface{}{1, 1, "坏数据", "", "todo", 2, nil, nil, "2026-01-01 00:00:00", "2026-01-01 00:00:00"}}},
		"tags":      map[string]interface{}{"columns": []interface{}{"id", "name", "color"}, "rows": []interface{}{}},
		"task_tags": map[string]interface{}{"columns": []interface{}{"task_id", "tag_id"}, "rows": []interface{}{}},
		"sessions":  map[string]interface{}{"columns": []interface{}{"token", "user_id", "expires_at"}, "rows": []interface{}{}},
	}
	if err := s.ImportAll(bad); err == nil {
		t.Fatal("预期导入因 username 重复失败")
	}
	boards, _ := s.ListBoardsByOwner(1)
	if len(boards) != 1 || boards[0].Name != "原看板" {
		t.Fatalf("导入失败后原看板应还在，实际 %+v", boards)
	}
	tasks, _ := s.ListTasksByBoard(bid, "")
	if len(tasks) != 1 || tasks[0].Title != "原任务" {
		t.Fatalf("导入失败后原任务应还在，实际 %+v", tasks)
	}
}

// ImportAll 成功时应还原出备份里的所有数据（含标签关联）
func TestImportRoundTrip(t *testing.T) {
	s := newTestStore(t)
	bid, _ := s.CreateBoard(&model.Board{OwnerID: 1, Name: "B", Color: "#fff"})
	tid, _ := s.CreateTask(&model.Task{BoardID: bid, Title: "T", Status: model.StatusTodo})

	data, err := s.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	// 再建点数据，验证导入会先清空再还原
	s.CreateTask(&model.Task{BoardID: bid, Title: "多余", Status: model.StatusTodo})

	if err := s.ImportAll(data); err != nil {
		t.Fatal(err)
	}
	tasks, _ := s.ListTasksByBoard(bid, "")
	if len(tasks) != 1 || tasks[0].ID != tid {
		t.Fatalf("导入后应只剩备份里的 1 条任务，实际 %+v", tasks)
	}
}

func TestImportRejectsBadColumn(t *testing.T) {
	s := newTestStore(t)
	bad := map[string]interface{}{
		"users": map[string]interface{}{
			// 列名里塞了一个不存在的列 "injected_column"
			"columns": []interface{}{"id", "username", "injected_column", "email", "password_hash", "display_name", "created_at"},
			"rows":    []interface{}{},
		},
		"boards":    map[string]interface{}{"columns": []interface{}{"id", "owner_id", "name", "color", "created_at"}, "rows": []interface{}{}},
		"tasks":     map[string]interface{}{"columns": []interface{}{"id", "board_id", "title", "description", "status", "priority", "assignee_id", "due_date", "created_at", "updated_at"}, "rows": []interface{}{}},
		"tags":      map[string]interface{}{"columns": []interface{}{"id", "name", "color"}, "rows": []interface{}{}},
		"task_tags": map[string]interface{}{"columns": []interface{}{"task_id", "tag_id"}, "rows": []interface{}{}},
		"sessions":  map[string]interface{}{"columns": []interface{}{"token", "user_id", "expires_at"}, "rows": []interface{}{}},
	}
	err := s.ImportAll(bad)
	if err == nil {
		t.Fatal("预期因非法列名报错")
	}
}

func TestExpiredSessionCleanup(t *testing.T) {
	s := newTestStore(t)
	// 插入一个已过期的会话
	_, err := s.DB().Exec(`INSERT INTO sessions (token, user_id, expires_at) VALUES ('expired-tok', 1, datetime('now', '-1 hour'))`)
	if err != nil {
		t.Fatal(err)
	}
	// GetSession 遇到过期应返回 nil 并删掉
	se, err := s.GetSession("expired-tok")
	if err != nil {
		t.Fatal(err)
	}
	if se != nil {
		t.Fatal("过期会话应返回 nil")
	}
	// 再次查询应不存在
	se, _ = s.GetSession("expired-tok")
	if se != nil {
		t.Fatal("过期会话应已被删除")
	}
}

func TestCleanupExpiredSessions(t *testing.T) {
	s := newTestStore(t)
	// 插入有效和过期会话各一条
	_ = s.CreateSession(&model.Session{Token: "active", UserID: 1, ExpiresAt: time.Now().Add(time.Hour)})
	_, _ = s.DB().Exec(`INSERT INTO sessions (token, user_id, expires_at) VALUES ('old1', 1, datetime('now', '-2 hour'))`)
	_, _ = s.DB().Exec(`INSERT INTO sessions (token, user_id, expires_at) VALUES ('old2', 1, datetime('now', '-1 day'))`)

	n, err := s.CleanupExpiredSessions()
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("应清理 2 条过期会话，实际 %d", n)
	}
	// 有效会话还在
	se, _ := s.GetSession("active")
	if se == nil {
		t.Fatal("有效会话不应被清理")
	}
}

func TestStatsDefault(t *testing.T) {
	s := newTestStore(t)
	stats, err := s.Stats(1)
	if err != nil {
		t.Fatal(err)
	}
	if stats["boards"] != 0 {
		t.Fatalf("无看板时 boards 应为 0，实际 %d", stats["boards"])
	}
	if stats["tasks"] != 0 {
		t.Fatalf("无任务时 tasks 应为 0，实际 %d", stats["tasks"])
	}
	// 建点数据再查
	bid, _ := s.CreateBoard(&model.Board{OwnerID: 1, Name: "B", Color: "#fff"})
	s.CreateTask(&model.Task{BoardID: bid, Title: "T", Status: model.StatusTodo})
	s.CreateTask(&model.Task{BoardID: bid, Title: "T2", Status: model.StatusTodo})
	s.CreateTask(&model.Task{BoardID: bid, Title: "D", Status: model.StatusDone})
	stats, _ = s.Stats(1)
	if stats["boards"] != 1 {
		t.Fatalf("看板数应为 1，实际 %d", stats["boards"])
	}
	if stats["tasks"] != 3 {
		t.Fatalf("任务总数应为 3，实际 %d", stats["tasks"])
	}
	if stats["todo"] != 2 {
		t.Fatalf("todo 应为 2，实际 %d", stats["todo"])
	}
	if stats["done"] != 1 {
		t.Fatalf("done 应为 1，实际 %d", stats["done"])
	}
}
