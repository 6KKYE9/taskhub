package service

import (
	"errors"
	"time"

	"taskhub/internal/model"
	"taskhub/internal/store"
)

// ErrForbidden 表示当前用户无权操作该资源。
var ErrForbidden = errors.New("无权操作该资源")

// TaskService 负责看板与任务的业务规则。
type TaskService struct {
	store *store.Store
}

// NewTaskService 构造任务服务。
func NewTaskService(s *store.Store) *TaskService {
	return &TaskService{store: s}
}

// CreateBoard 新建看板。
func (t *TaskService) CreateBoard(ownerID int64, name, color string) (int64, error) {
	if name == "" {
		return 0, errors.New("看板名称不能为空")
	}
	if color == "" {
		color = "#3498db"
	}
	return t.store.CreateBoard(&model.Board{OwnerID: ownerID, Name: name, Color: color})
}

// Boards 返回用户拥有的看板。
func (t *TaskService) Boards(ownerID int64) ([]model.Board, error) {
	return t.store.ListBoardsByOwner(ownerID)
}

// DeleteBoard 删除看板（需校验归属）。
func (t *TaskService) DeleteBoard(ownerID, boardID int64) error {
	b, err := t.store.GetBoard(boardID)
	if err != nil {
		return err
	}
	if b == nil {
		return errors.New("看板不存在")
	}
	if b.OwnerID != ownerID {
		return ErrForbidden
	}
	return t.store.DeleteBoard(boardID)
}

// CreateTask 在看板下新建任务。
func (t *TaskService) CreateTask(ownerID int64, boardID int64, title, desc string, status model.TaskStatus, priority int, due *time.Time) (int64, error) {
	if title == "" {
		return 0, errors.New("任务标题不能为空")
	}
	b, err := t.store.GetBoard(boardID)
	if err != nil {
		return 0, err
	}
	if b == nil || b.OwnerID != ownerID {
		return 0, ErrForbidden
	}
	if status == "" {
		status = model.StatusTodo
	}
	if priority <= 0 {
		priority = 2
	}
	return t.store.CreateTask(&model.Task{
		BoardID:     boardID,
		Title:       title,
		Description: desc,
		Status:      status,
		Priority:    priority,
		DueDate:     due,
	})
}

// Tasks 列出看板任务。status 为空表示全部。
func (t *TaskService) Tasks(ownerID, boardID int64, status string) ([]model.Task, error) {
	b, err := t.store.GetBoard(boardID)
	if err != nil {
		return nil, err
	}
	if b == nil || b.OwnerID != ownerID {
		return nil, ErrForbidden
	}
	return t.store.ListTasksByBoard(boardID, status)
}

// UpdateTask 更新任务。仅允许看板归属用户。
func (t *TaskService) UpdateTask(ownerID int64, task *model.Task) error {
	orig, err := t.store.GetTask(task.ID)
	if err != nil {
		return err
	}
	if orig == nil {
		return errors.New("任务不存在")
	}
	b, err := t.store.GetBoard(orig.BoardID)
	if err != nil {
		return err
	}
	if b == nil || b.OwnerID != ownerID {
		return ErrForbidden
	}
	// 保留不可变字段
	task.BoardID = orig.BoardID
	if task.Status == "" {
		task.Status = orig.Status
	}
	return t.store.UpdateTask(task)
}

// AddTag 给任务添加标签（标签名自动创建）。
func (t *TaskService) AddTag(ownerID, taskID int64, tagName, tagColor string) error {
	task, err := t.store.GetTask(taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return errors.New("任务不存在")
	}
	b, err := t.store.GetBoard(task.BoardID)
	if err != nil {
		return err
	}
	if b == nil || b.OwnerID != ownerID {
		return ErrForbidden
	}
	tagID, err := t.store.CreateTag(&model.Tag{Name: tagName, Color: tagColor})
	if err != nil {
		return err
	}
	return t.store.AddTagToTask(taskID, tagID)
}

// TaskTags 返回任务标签。
func (t *TaskService) TaskTags(ownerID, taskID int64) ([]model.Tag, error) {
	task, err := t.store.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, errors.New("任务不存在")
	}
	b, err := t.store.GetBoard(task.BoardID)
	if err != nil {
		return nil, err
	}
	if b == nil || b.OwnerID != ownerID {
		return nil, ErrForbidden
	}
	return t.store.ListTagsByTask(taskID)
}

// DeleteTask 删除任务。
func (t *TaskService) DeleteTask(ownerID, taskID int64) error {
	task, err := t.store.GetTask(taskID)
	if err != nil {
		return err
	}
	if task == nil {
		return errors.New("任务不存在")
	}
	b, err := t.store.GetBoard(task.BoardID)
	if err != nil {
		return err
	}
	if b == nil || b.OwnerID != ownerID {
		return ErrForbidden
	}
	return t.store.DeleteTask(taskID)
}

// Dashboard 返回用户概览统计。
func (t *TaskService) Dashboard(ownerID int64) (map[string]int, error) {
	return t.store.Stats(ownerID)
}
