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
	Sink  ActivitySink // 写操作后记录活动，可为 nil（不记日志）
}

// NewTaskService 构造任务服务。sink 可为 nil。
func NewTaskService(s *store.Store, sink ActivitySink) *TaskService {
	return &TaskService{store: s, Sink: sink}
}

// record 安全地把一条活动交给 sink（sink 为空或失败都不影响主流程）。
func (t *TaskService) record(boardID, userID int64, action, targetType string, targetID int64, detail string) {
	if t.Sink == nil {
		return
	}
	_ = t.Sink(&model.Activity{
		BoardID:    boardID,
		UserID:     &userID,
		Action:     action,
		TargetType: targetType,
		TargetID:   &targetID,
		Detail:     detail,
	})
}

// CreateBoard 新建看板。
func (t *TaskService) CreateBoard(ownerID int64, name, color string) (int64, error) {
	if name == "" {
		return 0, errors.New("看板名称不能为空")
	}
	if color == "" {
		color = "#3498db"
	}
	id, err := t.store.CreateBoard(&model.Board{OwnerID: ownerID, Name: name, Color: color})
	if err != nil {
		return 0, err
	}
	t.record(id, ownerID, "create", "board", id, "新建看板「"+name+"」")
	return id, nil
}

// Boards 返回用户拥有的看板。
func (t *TaskService) Boards(ownerID int64) ([]model.Board, error) {
	return t.store.ListBoardsByOwner(ownerID)
}

// GetBoard 返回看板（仅当用户拥有它，否则 ErrForbidden）。
func (t *TaskService) GetBoard(ownerID, boardID int64) (*model.Board, error) {
	b, err := t.store.GetBoard(boardID)
	if err != nil {
		return nil, err
	}
	if b == nil || b.OwnerID != ownerID {
		return nil, ErrForbidden
	}
	return b, nil
}

// SetShare 启用/关闭某看板的只读分享。token 为空串表示关闭。
func (t *TaskService) SetShare(boardID int64, token string) error {
	return t.store.SetBoardShare(boardID, token)
}

// GetBoardByShareToken 凭 token 取看板（分享只读用）。
func (t *TaskService) GetBoardByShareToken(token string) (*model.Board, error) {
	return t.store.GetBoardByShareToken(token)
}

// TasksByBoard 返回某看板下的全部任务（不做归属校验，供分享只读视图使用）。
func (t *TaskService) TasksByBoard(boardID int64) ([]model.Task, error) {
	return t.store.ListTasksByBoard(boardID, "")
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
	name := b.Name
	if err := t.store.DeleteBoard(boardID); err != nil {
		return err
	}
	t.record(boardID, ownerID, "delete", "board", boardID, "删除了看板「"+name+"」")
	return nil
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
	id, err := t.store.CreateTask(&model.Task{
		BoardID:     boardID,
		Title:       title,
		Description: desc,
		Status:      status,
		Priority:    priority,
		DueDate:     due,
	})
	if err != nil {
		return 0, err
	}
	t.record(boardID, ownerID, "create", "task", id, describeTask("create", title))
	return id, nil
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
	statusChanged := task.Status != "" && task.Status != orig.Status
	if task.Status == "" {
		task.Status = orig.Status
	}
	title := task.Title
	if title == "" {
		title = orig.Title
	}
	if err := t.store.UpdateTask(task); err != nil {
		return err
	}
	action := "update"
	if statusChanged {
		action = "status_change"
	}
	t.record(orig.BoardID, ownerID, action, "task", task.ID, describeTask(action, title))
	return nil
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
	if err := t.store.AddTagToTask(taskID, tagID); err != nil {
		return err
	}
	t.record(task.BoardID, ownerID, "tag", "task", taskID, "给任务「"+task.Title+"」加了标签「"+tagName+"」")
	return nil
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
	title := task.Title
	if err := t.store.DeleteTask(taskID); err != nil {
		return err
	}
	t.record(task.BoardID, ownerID, "delete", "task", taskID, describeTask("delete", title))
	return nil
}

// Dashboard 返回用户概览统计。
func (t *TaskService) Dashboard(ownerID int64) (map[string]int, error) {
	return t.store.Stats(ownerID)
}
