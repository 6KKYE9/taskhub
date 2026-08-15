// Package model 定义 TaskHub 的核心数据模型与公共类型。
package model

import "time"

// User 表示一个系统用户。
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"` // 不对外暴露密码哈希
	DisplayName  string    `json:"display_name"`
	CreatedAt    time.Time `json:"created_at"`
}

// Board 表示一块看板（属于某个用户）。
type Board struct {
	ID         int64     `json:"id"`
	OwnerID    int64     `json:"owner_id"`
	Name       string    `json:"name"`
	Color      string    `json:"color"`
	ShareToken string    `json:"share_token,omitempty"` // 非空时代表存在只读公开分享
	CreatedAt  time.Time `json:"created_at"`
}

// Activity 是看板上的操作流水（谁、何时、对什么、做了什么）。
// UserID 为 nil 表示系统/匿名（比如分享链接的访客触发的统计不算）。
type Activity struct {
	ID         int64     `json:"id"`
	BoardID    int64     `json:"board_id"`
	UserID     *int64    `json:"user_id,omitempty"`
	Action     string    `json:"action"`      // create / update / delete / status_change ...
	TargetType string    `json:"target_type"` // board / task / tag
	TargetID   *int64    `json:"target_id,omitempty"`
	Detail     string    `json:"detail"` // 人类可读的一行描述
	CreatedAt  time.Time `json:"created_at"`
}

// TaskStatus 表示任务状态。
type TaskStatus string

const (
	StatusTodo       TaskStatus = "todo"
	StatusInProgress TaskStatus = "in_progress"
	StatusDone       TaskStatus = "done"
	StatusArchived   TaskStatus = "archived"
)

// Task 表示看板上的一条任务。
type Task struct {
	ID          int64      `json:"id"`
	BoardID     int64      `json:"board_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      TaskStatus `json:"status"`
	Priority    int        `json:"priority"` // 1=低 2=中 3=高
	AssigneeID  int64      `json:"assignee_id,omitempty"`
	DueDate     *time.Time `json:"due_date,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Tag 表示一个标签。
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// TaskTag 是任务与标签的关联（多对多）。
type TaskTag struct {
	TaskID int64 `json:"task_id"`
	TagID  int64 `json:"tag_id"`
}

// Session 表示登录会话（简化版，使用令牌）。
type Session struct {
	Token     string    `json:"token"`
	UserID    int64     `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}
