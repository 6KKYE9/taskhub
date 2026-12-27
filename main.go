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
	"time"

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
	case "import":
		runImport(args)
	case "reset":
		runReset(args)
	case "stats":
		runStats(args)
	case "due":
		runDue(args)
	case "help", "-help", "--help", "-h":
		printHelp()
	default:
		fmt.Printf("未知子命令: %s\n", cmd)
		fmt.Println("可用命令: serve(默认) | version | reset | stats | export | import | help")
		os.Exit(1)
	}
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "HTTP 监听地址")
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	seed := fs.Bool("seed", true, "若数据库为空则写入演示数据")
	reset := fs.Bool("reset", false, "启动前清空所有数据（不可逆，建议配合 -seed 重新写入演示数据）")
	_ = fs.Parse(args)

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()

	if *reset {
		if err := st.Reset(); err != nil {
			log.Fatalf("重置数据库失败: %v", err)
		}
		log.Println("已清空所有数据，正在重新写入演示数据（若开启 -seed）")
	}

	authSvc := service.NewAuthService(st)
	hub := api.NewSSEHub() // 实时推送广播器
	taskSvc := service.NewTaskService(st, nil)
	activitySvc := service.NewActivityService(st)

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

	svc := &api.Services{Auth: authSvc, Task: taskSvc, Activity: activitySvc}
	server := api.NewServer(svc, hub)
	handler := server.Handler(webDir)

	// 后台定期清理过期会话，避免数据库中残留死 session
	go func() {
		for range time.Tick(15 * time.Minute) {
			if n, err := st.CleanupExpiredSessions(); err == nil && n > 0 {
				log.Printf("清理了 %d 条过期会话", n)
			}
		}
	}()

	fmt.Printf("TaskHub %s 已启动 → http://localhost%s\n", Version, *addr)
	fmt.Println("默认演示账号: demo / demo123")
	srv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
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

// printHelp 把常用命令列出来，省得每次去翻 README
func printHelp() {
	fmt.Println(`TaskHub - 轻量任务看板

命令:
  serve     启动 Web 服务（默认）  taskhub serve [-addr :8080] [-db taskhub.db] [-seed] [-reset]
  version   查看版本号
  reset     清空所有数据（不启动服务） taskhub reset [-db taskhub.db] --yes
  stats     直接看数据库里的看板/任务统计（不启动服务）
  due       列出未完成且设了截止日期的任务（逾期/剩余天数）
  export    导出整个数据库为 JSON   taskhub export [-db taskhub.db] [-o backup.json]
  import    从备份 JSON 恢复数据     taskhub import [-db taskhub.db] [-i backup.json] --yes
  help      显示本帮助

serve 的几个开关:
  -addr   监听地址，默认 :8080
  -db     数据库文件，默认 taskhub.db
  -seed   数据库为空时写入演示数据（默认开）
  -reset  启动前清空所有数据，通常配合 -seed 重新写一份

启动后访问 http://localhost:8080 ，默认账号 demo / demo123`)
}

// runReset 不启动服务，直接清空数据库（不可逆）。
func runReset(args []string) {
	fs := flag.NewFlagSet("reset", flag.ExitOnError)
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	yes := fs.Bool("yes", false, "确认清空，不加此参数不会执行")
	_ = fs.Parse(args)

	if !*yes {
		fmt.Printf("这将清空 %s 的全部数据且无法恢复，确认请加 --yes\n", *dbPath)
		return
	}
	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()
	if err := st.Reset(); err != nil {
		log.Fatalf("清空失败: %v", err)
	}
	fmt.Printf("已清空 %s 的全部数据\n", *dbPath)
}

// runStats 直接连接 SQLite 打印看板与任务的总览统计（无需启动 Web 服务）。

// runImport 从 export 出的 JSON 备份恢复数据库（会先清空现有数据）
func runImport(args []string) {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	in := fs.String("i", "taskhub-backup.json", "备份文件路径（export 的产物）")
	yes := fs.Bool("yes", false, "确认覆盖现有数据")
	_ = fs.Parse(args)

	if !*yes {
		fmt.Printf("这将用 %s 覆盖 %s 的全部数据，确认请加 --yes\n", *in, *dbPath)
		return
	}
	b, err := os.ReadFile(*in)
	if err != nil {
		log.Fatalf("读取备份失败: %v", err)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(b, &payload); err != nil {
		log.Fatalf("解析备份失败: %v", err)
	}
	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		log.Fatalf("备份格式不对，没有 data 字段")
	}

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	if err := st.ImportAll(data); err != nil {
		log.Fatalf("导入失败: %v", err)
	}
	fmt.Printf("已从 %s 恢复数据到 %s\n", *in, *dbPath)
}

func runStats(args []string) {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	_ = fs.Parse(args)

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	fmt.Println("TaskHub 总览")
	printTaskStats(st)
}

// runDue 列出还没做完、又设了截止日期的任务，按到期时间排，过期的标出来。
func runDue(args []string) {
	fs := flag.NewFlagSet("due", flag.ExitOnError)
	dbPath := fs.String("db", "taskhub.db", "SQLite 数据库文件路径")
	_ = fs.Parse(args)

	st, err := store.New(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	tasks, err := st.DueTasks()
	if err != nil {
		log.Fatalf("查询失败: %v", err)
	}
	if len(tasks) == 0 {
		fmt.Println("没有待办且设了截止日期的任务，挺轻松～")
		return
	}
	now := time.Now()
	fmt.Println("待办截止提醒（按到期时间）")
	for _, t := range tasks {
		status := "待办"
		if t.Status == "in_progress" {
			status = "进行中"
		}
		due := t.DueDate.Format("2006-01-02")
		left := int(t.DueDate.Sub(now).Hours() / 24)
		when := fmt.Sprintf("还有 %d 天", left)
		if left < 0 {
			when = fmt.Sprintf("已逾期 %d 天", -left)
		} else if left == 0 {
			when = "就是今天"
		}
		fmt.Printf("  [%s] P%d %s  →  %s (%s)\n", status, t.Priority, t.Title, due, when)
	}
}

// printTaskStats 直接查询数据库，输出看板数、任务数、各状态分布与用户数。
func printTaskStats(st *store.Store) {
	db := st.DB()
	var boards, tasks, todo, inProgress, done, users int
	errs := []error{
		db.QueryRow(`SELECT COUNT(*) FROM boards`).Scan(&boards),
		db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&tasks),
		db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status='todo'`).Scan(&todo),
		db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status='in_progress'`).Scan(&inProgress),
		db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status='done'`).Scan(&done),
		db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users),
	}
	for _, e := range errs {
		if e != nil {
			log.Printf("统计查询出错: %v", e)
			return
		}
	}
	fmt.Printf("  看板数量 : %d\n", boards)
	fmt.Printf("  用户数量 : %d\n", users)
	fmt.Printf("  任务总数 : %d\n", tasks)
	fmt.Printf("  ├─ 待办   : %d\n", todo)
	fmt.Printf("  ├─ 进行中 : %d\n", inProgress)
	fmt.Printf("  └─ 已完成 : %d\n", done)
	if tasks > 0 {
		rate := float64(done) / float64(tasks) * 100
		fmt.Printf("  完成率   : %.1f%%\n", rate)
	}
}
