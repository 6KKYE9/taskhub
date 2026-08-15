package service

import (
	"fmt"

	"taskhub/internal/model"
	"taskhub/internal/store"
)

// ActivitySink 用来把一条活动记录落库并广播。放在 service 层调用，
// 这样业务逻辑（增删改）写完数据后顺手记一笔，调用方不用每个接口都记得。
// 返回 error 仅用于记录落库失败，广播失败由实现内部吞掉，不影响主流程。
type ActivitySink func(a *model.Activity) error

// ActivityService 负责活动日志的读取与写入。
type ActivityService struct {
	store *store.Store
}

// NewActivityService 构造活动服务。
func NewActivityService(s *store.Store) *ActivityService {
	return &ActivityService{store: s}
}

// Record 写入一条活动（同时供 SSE 广播在外部触发）。
func (a *ActivityService) Record(activity *model.Activity) error {
	return a.store.AddActivity(activity)
}

// Recent 返回某个看板最近的活动。
func (a *ActivityService) Recent(boardID int64, limit int) ([]model.Activity, error) {
	return a.store.ListActivitiesByBoard(boardID, limit)
}

// describeTask 把任务写操作拼成人类可读的一行，给活动详情用。
func describeTask(action, title string) string {
	switch action {
	case "create":
		return fmt.Sprintf("新建任务「%s」", title)
	case "update":
		return fmt.Sprintf("修改了任务「%s」", title)
	case "delete":
		return fmt.Sprintf("删除了任务「%s」", title)
	case "status_change":
		return fmt.Sprintf("把任务「%s」挪了状态", title)
	default:
		return title
	}
}
