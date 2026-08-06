// TaskHub 是一个用 Go 标准库 + 纯 Go SQLite 实现的轻量任务看板应用。
// 包含用户、看板、任务、标签、REST API 与网页界面，单文件二进制即可运行。
package main

import (
	"encoding/json"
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

// Version 由构建时 -ldflags 注入，便于确认部署版本。
var Version = "dev"

func main() {
	// 子命令：serve（默认）/ version / export
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && args[0] != "-addr" && args[0] != "-db" && args[0] != "-seed" && !stringsHasPrefixDash(args[0]) {
		cmd = args[0]
		args = args[1:]
	}

	switch cmd {
	case "serve":
		runServe(args)
	case "version", "-version", "--version", "-v":
		fmt.Printf("TaskHub %s\n", Version)
	case "export":
		runExport(args)
	default:
		fmt.Printf("未知子命令: %s\n", cmd)
		fmt.Println("可用命令: serve(默认) | version | export")
		os.Exit(1)
	}
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "HTTP 监听地址")
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	seed := fs.Bool("seed", true, "若数据库为空则写入演示数据")
	_ = fs.Parse(args)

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

	fmt.Printf("TaskHub %s 已启动 → http://localhost%s\n", Version, *addr)
	fmt.Println("默认演示账号: demo / demo123")
	log.Fatal(http.ListenAndServe(*addr, handler))
}

func runExport(args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	out := fs.String("o", "taskhub-backup.json", "导出文件路径")
	_ = fs.Parse(args)

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	data, err := st.ExportAll()
	if err != nil {
		log.Fatalf("导出失败: %v", err)
	}
	payload := map[string]interface{}{
		"tool":    "taskhub",
		"version": Version,
		"data":    data,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		log.Fatalf("序列化失败: %v", err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatalf("写入文件失败: %v", err)
	}
	fmt.Printf("已导出数据库 %s 到 %s\n", *dbPath, *out)
}

func stringsHasPrefixDash(s string) bool {
	return len(s) >= 1 && s[0] == '-'
}
