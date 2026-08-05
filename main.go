// TaskHub 是一个用 Go 标准库 + 纯 Go SQLite 实现的轻量任务看板应用。
// 包含用户、看板、任务、标签、REST API 与网页界面，单文件二进制即可运行。
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"taskhub/internal/api"
	"taskhub/internal/service"
	"taskhub/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dbPath := flag.String("db", "taskhub.db", "SQLite 数据库文件路径")
	seed := flag.Bool("seed", true, "若数据库为空则写入演示数据")
	flag.Parse()

	// 数据库连接
	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()

	authSvc := service.NewAuthService(st)
	taskSvc := service.NewTaskService(st)

	if *seed {
		seedIfEmpty(st, authSvc, taskSvc)
	}

	// 静态资源目录（优先使用可执行文件同级的 web 目录）
	webDir := "web"
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "web")
		if _, err := os.Stat(candidate); err == nil {
			webDir = candidate
		}
	}

	svc := &api.Services{Auth: authSvc, Task: taskSvc}
	server := api.NewServer(svc)
	handler := server.Handler(webDir)

	fmt.Printf("TaskHub 已启动 → http://localhost%s\n", *addr)
	fmt.Println("默认演示账号: demo / demo123")
	log.Fatal(http.ListenAndServe(*addr, handler))
}
