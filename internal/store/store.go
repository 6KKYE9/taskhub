// Package store 负责所有数据持久化（使用纯 Go 的 SQLite 驱动 modernc.org/sqlite）。
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 纯 Go SQLite 驱动，无需 CGO

	"taskhub/internal/model"
)

// Store 封装数据库连接与通用操作。
type Store struct {
	db *sql.DB
}

// New 打开数据库并初始化表结构。
func New(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// 开启外键约束（SQLite 默认关闭）。
	if _, err := db.Exec(`PRAGMA foreign_keys = ON;`); err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close 关闭数据库连接。
func (s *Store) Close() error {
	return s.db.Close()
}

// Reset 把业务数据全清了（表还在），想从头来一遍时用。
// 提醒：用户/看板/任务/标签/会话都会没，没得撤。
func (s *Store) Reset() error {
	tables := []string{"activities", "task_tags", "sessions", "tasks", "tags", "boards", "users"}
	for _, tbl := range tables {
		if _, err := s.db.Exec(`DELETE FROM ` + tbl); err != nil {
			return fmt.Errorf("清空表 %s 失败: %w", tbl, err)
		}
	}
	return nil
}

// DB 暴露底层 *sql.DB，供事务/测试使用。
func (s *Store) DB() *sql.DB { return s.db }

// migrate 创建所有表（若不存在）。
func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT UNIQUE NOT NULL,
    email TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    display_name TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS boards (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT '#3498db',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo',
    priority INTEGER NOT NULL DEFAULT 2,
    assignee_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    due_date DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS tags (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL,
    color TEXT NOT NULL DEFAULT '#95a5a6'
);
CREATE TABLE IF NOT EXISTS task_tags (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, tag_id)
);
CREATE TABLE IF NOT EXISTS sessions (
    token TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at DATETIME NOT NULL
);
CREATE TABLE IF NOT EXISTS activities (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id INTEGER,
    detail TEXT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// 老库可能没有 share_token 列，这里补上（SQLite 支持直接加列，不会动已有数据）。
	return s.addColumns()
}

// addColumns 给可能缺列的旧表补列，保证升级已有数据库时不崩。
func (s *Store) addColumns() error {
	// 看板分享：生成一个公开只读 token，外人凭链接能看不能改。
	if _, err := s.db.Exec(`ALTER TABLE boards ADD COLUMN share_token TEXT NOT NULL DEFAULT ''`); err != nil {
		// 列已存在时 SQLite 报 duplicate column，忽略即可。
		if !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return nil
}

// ---------- 用户 ----------

// CreateUser 创建用户。passwordHash 应为已哈希后的密码。
func (s *Store) CreateUser(u *model.User, passwordHash string) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO users (username, email, password_hash, display_name, created_at) VALUES (?,?,?,?,?)`,
		u.Username, u.Email, passwordHash, u.DisplayName, time.Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetUserByUsername 按用户名查询用户。
func (s *Store) GetUserByUsername(username string) (*model.User, error) {
	return s.queryUser(`SELECT id, username, email, password_hash, display_name, created_at FROM users WHERE username = ?`, username)
}

// GetUserByID 按 ID 查询用户。
func (s *Store) GetUserByID(id int64) (*model.User, error) {
	return s.queryUser(`SELECT id, username, email, password_hash, display_name, created_at FROM users WHERE id = ?`, id)
}

func (s *Store) queryUser(query string, args ...interface{}) (*model.User, error) {
	u := &model.User{}
	err := s.db.QueryRow(query, args...).Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

// ---------- 看板 ----------

// CreateBoard 创建看板。顺手生成一个分享 token（默认不启用，置空串即可通过 UpdateBoardShare 开启）。
func (s *Store) CreateBoard(b *model.Board) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO boards (owner_id, name, color, share_token, created_at) VALUES (?,?,?,?,?)`,
		b.OwnerID, b.Name, b.Color, b.ShareToken, time.Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListBoardsByOwner 列出某用户拥有的看板。
func (s *Store) ListBoardsByOwner(ownerID int64) ([]model.Board, error) {
	rows, err := s.db.Query(`SELECT id, owner_id, name, color, share_token, created_at FROM boards WHERE owner_id = ? ORDER BY id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Board
	for rows.Next() {
		var b model.Board
		if err := rows.Scan(&b.ID, &b.OwnerID, &b.Name, &b.Color, &b.ShareToken, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetBoard 按 ID 查询看板。
func (s *Store) GetBoard(id int64) (*model.Board, error) {
	b := &model.Board{}
	err := s.db.QueryRow(`SELECT id, owner_id, name, color, share_token, created_at FROM boards WHERE id = ?`, id).
		Scan(&b.ID, &b.OwnerID, &b.Name, &b.Color, &b.ShareToken, &b.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// GetBoardByShareToken 凭分享 token 取看板（只读分享用，找不到返回 nil）。
func (s *Store) GetBoardByShareToken(token string) (*model.Board, error) {
	b := &model.Board{}
	err := s.db.QueryRow(`SELECT id, owner_id, name, color, share_token, created_at FROM boards WHERE share_token = ?`, token).
		Scan(&b.ID, &b.OwnerID, &b.Name, &b.Color, &b.ShareToken, &b.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// SetBoardShare 启用/停用某个看板的分享。token 为空串表示关闭分享。
func (s *Store) SetBoardShare(boardID int64, token string) error {
	_, err := s.db.Exec(`UPDATE boards SET share_token = ? WHERE id = ?`, token, boardID)
	return err
}

// DeleteBoard 删除看板（级联删除其任务、活动）。
func (s *Store) DeleteBoard(id int64) error {
	_, err := s.db.Exec(`DELETE FROM boards WHERE id = ?`, id)
	return err
}

// ---------- 活动日志 ----------

// AddActivity 写入一条活动记录。userID 可为 0（表示匿名/系统）。
func (s *Store) AddActivity(a *model.Activity) error {
	_, err := s.db.Exec(
		`INSERT INTO activities (board_id, user_id, action, target_type, target_id, detail, created_at) VALUES (?,?,?,?,?,?,?)`,
		a.BoardID, nullInt64(ptrToInt64(a.UserID)), a.Action, a.TargetType, a.TargetID, a.Detail, time.Now())
	return err
}

// ListActivitiesByBoard 取某看板最近的活动（按时间倒序，limit 限制条数）。
func (s *Store) ListActivitiesByBoard(boardID int64, limit int) ([]model.Activity, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(
		`SELECT id, board_id, user_id, action, target_type, target_id, detail, created_at
		 FROM activities WHERE board_id = ? ORDER BY id DESC LIMIT ?`, boardID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Activity
	for rows.Next() {
		var a model.Activity
		var uid sql.NullInt64
		if err := rows.Scan(&a.ID, &a.BoardID, &uid, &a.Action, &a.TargetType, &a.TargetID, &a.Detail, &a.CreatedAt); err != nil {
			return nil, err
		}
		if uid.Valid {
			v := uid.Int64
			a.UserID = &v
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ptrToInt64 把 *int64 转成 int64（nil 变 0），配合 nullInt64 写库。
func ptrToInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ---------- 任务 ----------

// CreateTask 创建任务。
func (s *Store) CreateTask(t *model.Task) (int64, error) {
	now := time.Now()
	res, err := s.db.Exec(
		`INSERT INTO tasks (board_id, title, description, status, priority, assignee_id, due_date, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		t.BoardID, t.Title, t.Description, string(t.Status), t.Priority, nullInt64(t.AssigneeID), t.DueDate, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetTask 按 ID 查询任务。
func (s *Store) GetTask(id int64) (*model.Task, error) {
	t := &model.Task{}
	var status string
	var due *time.Time
	var assignee sql.NullInt64
	err := s.db.QueryRow(
		`SELECT id, board_id, title, description, status, priority, assignee_id, due_date, created_at, updated_at FROM tasks WHERE id = ?`, id).
		Scan(&t.ID, &t.BoardID, &t.Title, &t.Description, &status, &t.Priority, &assignee, &due, &t.CreatedAt, &t.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.Status = model.TaskStatus(status)
	if assignee.Valid {
		t.AssigneeID = assignee.Int64
	}
	if due != nil {
		t.DueDate = due
	}
	return t, nil
}

// ListTasksByBoard 列出看板下的任务，可按状态过滤（空表示不过滤）。
func (s *Store) ListTasksByBoard(boardID int64, status string) ([]model.Task, error) {
	query := `SELECT id, board_id, title, description, status, priority, assignee_id, due_date, created_at, updated_at FROM tasks WHERE board_id = ?`
	args := []interface{}{boardID}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY priority DESC, id`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		var t model.Task
		var st string
		var due *time.Time
		var assignee sql.NullInt64
		if err := rows.Scan(&t.ID, &t.BoardID, &t.Title, &t.Description, &st, &t.Priority, &assignee, &due, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.Status = model.TaskStatus(st)
		if assignee.Valid {
			t.AssigneeID = assignee.Int64
		}
		if due != nil {
			t.DueDate = due
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UpdateTask 更新任务字段。只覆盖调用方显式给的非零字段，其余保留原值，
// 避免上层只传部分字段时把 assignee / due_date 误写成空（之前的 bug）。
func (s *Store) UpdateTask(t *model.Task) error {
	orig, err := s.GetTask(t.ID)
	if err != nil {
		return err
	}
	if orig == nil {
		return fmt.Errorf("任务不存在: id=%d", t.ID)
	}
	title := t.Title
	if title == "" {
		title = orig.Title
	}
	desc := t.Description
	if desc == "" {
		desc = orig.Description
	}
	status := t.Status
	if status == "" {
		status = orig.Status
	}
	priority := t.Priority
	if priority == 0 {
		priority = orig.Priority
	}
	assignee := t.AssigneeID
	if assignee == 0 {
		assignee = orig.AssigneeID
	}
	var due *time.Time
	if t.DueDate != nil {
		due = t.DueDate
	} else {
		due = orig.DueDate
	}
	_, err = s.db.Exec(
		`UPDATE tasks SET title=?, description=?, status=?, priority=?, assignee_id=?, due_date=?, updated_at=? WHERE id=?`,
		title, desc, string(status), priority, nullInt64(assignee), due, time.Now(), t.ID)
	return err
}

// DeleteTask 删除任务。
func (s *Store) DeleteTask(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	return err
}

// ---------- 标签 ----------

// CreateTag 创建标签（若名称已存在则返回已存在的标签）。
func (s *Store) CreateTag(tag *model.Tag) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM tags WHERE name = ?`, tag.Name).Scan(&id)
	if err == nil {
		return id, nil
	}
	res, err := s.db.Exec(`INSERT INTO tags (name, color) VALUES (?,?)`, tag.Name, tag.Color)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// AddTagToTask 给任务添加标签。
func (s *Store) AddTagToTask(taskID, tagID int64) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO task_tags (task_id, tag_id) VALUES (?,?)`, taskID, tagID)
	return err
}

// ListTagsByTask 列出任务关联的标签。
func (s *Store) ListTagsByTask(taskID int64) ([]model.Tag, error) {
	rows, err := s.db.Query(`SELECT t.id, t.name, t.color FROM tags t JOIN task_tags tt ON tt.tag_id = t.id WHERE tt.task_id = ?`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Tag
	for rows.Next() {
		var t model.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---------- 会话 ----------

// CreateSession 创建登录会话。
func (s *Store) CreateSession(session *model.Session) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO sessions (token, user_id, expires_at) VALUES (?,?,?)`,
		session.Token, session.UserID, session.ExpiresAt)
	return err
}

// GetSession 按令牌查询会话（过期返回 nil，顺手删掉过期记录防泄漏）。
func (s *Store) GetSession(token string) (*model.Session, error) {
	se := &model.Session{}
	err := s.db.QueryRow(`SELECT token, user_id, expires_at FROM sessions WHERE token = ?`, token).
		Scan(&se.Token, &se.UserID, &se.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if time.Now().After(se.ExpiresAt) {
		_ = s.DeleteSession(token)
		return nil, nil
	}
	return se, nil
}

// CleanupExpiredSessions 清理所有已过期的会话记录，返回清理数量。
func (s *Store) CleanupExpiredSessions() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= datetime('now')`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteSession 删除会话（登出）。
func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// Stats 返回看板概览统计（用于仪表盘）。
func (s *Store) Stats(ownerID int64) (map[string]int, error) {
	out := map[string]int{"boards": 0, "tasks": 0, "todo": 0, "in_progress": 0, "done": 0}
	// 该用户看板下的任务统计
	query := `SELECT t.status, COUNT(*) FROM tasks t
              JOIN boards b ON b.id = t.board_id
              WHERE b.owner_id = ? GROUP BY t.status`
	rows, err := s.db.Query(query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var c int
		if err := rows.Scan(&st, &c); err != nil {
			return nil, err
		}
		out[st] = c
		out["tasks"] += c
	}
	boards, err := s.ListBoardsByOwner(ownerID)
	if err != nil {
		return nil, err
	}
	out["boards"] = len(boards)
	return out, nil
}

// DueTasks 返回所有「未做完且有截止日期」的任务，按到期时间从近到远排。
// 用于命令行里快速看哪些事该抓紧了（已 done / archived 的不算）。
func (s *Store) DueTasks() ([]model.Task, error) {
	query := `SELECT id, board_id, title, description, status, priority, assignee_id, due_date, created_at, updated_at
               FROM tasks
               WHERE due_date IS NOT NULL AND status NOT IN ('done','archived')
               ORDER BY due_date ASC`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		var t model.Task
		var st string
		var due *time.Time
		var assignee sql.NullInt64
		if err := rows.Scan(&t.ID, &t.BoardID, &t.Title, &t.Description, &st, &t.Priority, &assignee, &due, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.Status = model.TaskStatus(st)
		if assignee.Valid {
			t.AssigneeID = assignee.Int64
		}
		if due != nil {
			t.DueDate = due
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// nullInt64 把 0 转换为 SQL NULL（用于可选外键）。
func nullInt64(v int64) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

// ---------- 数据导出（备份） ----------

// ExportRow 是一行通用记录，用于 JSON 备份。
type ExportRow struct {
	Table string          `json:"table"`
	Cols  []string        `json:"columns"`
	Rows  [][]interface{} `json:"rows"`
}

// ExportAll 把核心表（users/boards/tasks/tags/task_tags/sessions）导出为结构化的 JSON。
// 用于备份与迁移，保留原始列值。
func (s *Store) ExportAll() (map[string]interface{}, error) {
	tables := []string{"users", "boards", "tasks", "tags", "task_tags", "sessions", "activities"}
	out := map[string]interface{}{}
	for _, tbl := range tables {
		rows, err := s.db.Query(`SELECT * FROM ` + tbl)
		if err != nil {
			return nil, fmt.Errorf("导出表 %s 失败: %w", tbl, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, err
		}
		// 转成 []interface{}，和 ImportAll 里断言的类型对上，否则导入时断言失败会整表跳过
		colIface := make([]interface{}, len(cols))
		for i, c := range cols {
			colIface[i] = c
		}
		var records [][]interface{}
		for rows.Next() {
			vals := make([]interface{}, len(cols))
			ptrs := make([]interface{}, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return nil, err
			}
			// 把 []byte 转成字符串，便于 JSON 序列化
			clean := make([]interface{}, len(vals))
			for i, v := range vals {
				if b, ok := v.([]byte); ok {
					clean[i] = string(b)
				} else {
					clean[i] = v
				}
			}
			records = append(records, clean)
		}
		rows.Close()
		out[tbl] = map[string]interface{}{
			"columns": colIface,
			"rows":    records,
		}
	}
	return out, nil
}

// validColumns 是每个表允许的列名白名单，ImportAll 用。
// 备份 JSON 里的列名必须在这个集合里才允许拼进 SQL，防止注入。
var validColumns = map[string]map[string]bool{
	"users":      {"id": true, "username": true, "email": true, "password_hash": true, "display_name": true, "created_at": true},
	"boards":     {"id": true, "owner_id": true, "name": true, "color": true, "share_token": true, "created_at": true},
	"tasks":      {"id": true, "board_id": true, "title": true, "description": true, "status": true, "priority": true, "assignee_id": true, "due_date": true, "created_at": true, "updated_at": true},
	"tags":       {"id": true, "name": true, "color": true},
	"task_tags":  {"task_id": true, "tag_id": true},
	"sessions":   {"token": true, "user_id": true, "expires_at": true},
	"activities": {"id": true, "board_id": true, "user_id": true, "action": true, "target_type": true, "target_id": true, "detail": true, "created_at": true},
}

// ImportAll 把 ExportAll 导出的数据写回数据库。
// 会先清掉现有数据（保留表结构），再按原样插入，相当于"恢复备份"。
// 注意 id 是自增列，但 SQLite 允许显式插入，这里连同原 id 一起写回去，外键关系才对得上。
func (s *Store) ImportAll(data map[string]interface{}) error {
	// 清空要按依赖反序（子表先清），插入要按依赖正序（父表先插），否则外键会报错
	deleteOrder := []string{"activities", "task_tags", "sessions", "tasks", "tags", "boards", "users"}
	insertOrder := []string{"users", "boards", "tasks", "tags", "task_tags", "sessions", "activities"}
	// 整个恢复过程放进一个事务：先清空再插入，任意一步失败就整体回滚，
	// 这样哪怕备份里有问题，也不会把现有数据清了却恢复不完整（之前会丢数据）。
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	rollback := func(e error) error {
		_ = tx.Rollback()
		return e
	}
	if _, err := tx.Exec(`PRAGMA foreign_keys = ON;`); err != nil {
		return rollback(fmt.Errorf("开启外键失败: %w", err))
	}
	// 先按依赖反序清空
	for _, tbl := range deleteOrder {
		if _, err := tx.Exec(`DELETE FROM ` + tbl); err != nil {
			return rollback(fmt.Errorf("清空表 %s 失败: %w", tbl, err))
		}
	}
	for _, tbl := range insertOrder {
		raw, ok := data[tbl]
		if !ok {
			continue
		}
		obj, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		cols, _ := obj["columns"].([]interface{})
		var rows [][]interface{}
		switch r := obj["rows"].(type) {
		case [][]interface{}:
			rows = r
		case []interface{}:
			// 兼容手写/外部构造的单层 []interface{} 包一行的情况
			for _, e := range r {
				if rr, ok := e.([]interface{}); ok {
					rows = append(rows, rr)
				}
			}
		}
		if len(cols) == 0 {
			continue
		}
		colNames := make([]string, len(cols))
		for i, c := range cols {
			colNames[i] = fmt.Sprintf("%v", c)
		}
		// 白名单校验：列名必须在该表的合法列集合里，防止备份 JSON 里塞恶意内容注入 SQL
		if allowed, ok := validColumns[tbl]; ok {
			for _, cn := range colNames {
				if !allowed[cn] {
					return rollback(fmt.Errorf("表 %s 含非法列名: %q", tbl, cn))
				}
			}
		}
		ph := make([]string, len(colNames))
		for i := range ph {
			ph[i] = "?"
		}
		query := `INSERT INTO ` + tbl + ` (` + strings.Join(colNames, ",") + `) VALUES (` + strings.Join(ph, ",") + `)`
		for _, row := range rows {
			if _, err := tx.Exec(query, row...); err != nil {
				return rollback(fmt.Errorf("导入表 %s 失败: %w", tbl, err))
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return rollback(fmt.Errorf("提交导入失败: %w", err))
	}
	return nil
}
