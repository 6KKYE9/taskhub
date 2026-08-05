package main

import (
	"log"
	"time"

	"taskhub/internal/model"
	"taskhub/internal/service"
	"taskhub/internal/store"
)

// seedIfEmpty 在数据库为空时写入演示数据，方便首次体验。
func seedIfEmpty(s *store.Store, auth *service.AuthService, task *service.TaskService) {
	u, err := s.GetUserByUsername("demo")
	if err != nil {
		log.Println("种子检查失败:", err)
		return
	}
	if u != nil {
		return // 已存在，跳过
	}

	uid, err := auth.Register("demo", "demo@taskhub.local", "演示用户", "demo123")
	if err != nil {
		log.Println("种子用户注册失败:", err)
		return
	}

	boardID, err := task.CreateBoard(uid, "产品迭代", "#3b82f6")
	if err != nil {
		log.Println("种子看板失败:", err)
		return
	}
	_, _ = task.CreateBoard(uid, "个人待办", "#22c55e")

	samples := []struct {
		title  string
		status model.TaskStatus
		pri    int
		days   int
	}{
		{"整理需求文档", model.StatusDone, 2, -3},
		{"设计数据库表结构", model.StatusDone, 3, -2},
		{"实现用户登录接口", model.StatusInProgress, 3, 1},
		{"编写前端看板页面", model.StatusInProgress, 2, 2},
		{"补充单元测试用例", model.StatusTodo, 2, 4},
		{"准备部署文档", model.StatusTodo, 1, 6},
	}
	for _, s := range samples {
		due := time.Now().AddDate(0, 0, s.days)
		id, err := task.CreateTask(uid, boardID, s.title, "由种子数据自动生成", s.status, s.pri, &due)
		if err != nil {
			log.Println("种子任务失败:", err)
			continue
		}
		if s.pri == 3 {
			_ = task.AddTag(uid, id, "紧急", "#ef4444")
		}
	}
	log.Println("已写入演示数据，账号 demo / demo123")
}
