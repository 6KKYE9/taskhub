// Package api 暴露 TaskHub 的 HTTP 接口（REST + 静态页面）。
// 仅使用标准库，自带轻量路由与中间件，无外部框架依赖。
package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"taskhub/internal/model"
	"taskhub/internal/service"
)

// Services 聚合各业务服务。
type Services struct {
	Auth     *service.AuthService
	Task     *service.TaskService
	Activity *service.ActivityService
}

// Server 持有 HTTP 处理所需依赖。
type Server struct {
	svc *Services
	hub *SSEHub // 实时事件广播器，可为 nil
}

// NewServer 构造 API 服务器。hub 为 nil 时不启用实时推送。
func NewServer(svc *Services, hub *SSEHub) *Server {
	s := &Server{svc: svc, hub: hub}
	// 把"写活动"挂到任务服务：落库 + 广播给同看板的在线用户 + 通知前端刷新看板。
	if hub != nil && svc.Activity != nil {
		svc.Task.Sink = func(a *model.Activity) error {
			if err := svc.Activity.Record(a); err != nil {
				return err
			}
			hub.Broadcast(a.BoardID, Event{Type: "activity", Data: a})
			hub.Broadcast(a.BoardID, Event{Type: "tasks_changed", Data: map[string]int64{"board": a.BoardID, "activity_id": a.ID}})
			return nil
		}
	}
	return s
}

// writeJSON 写 JSON 响应。
func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// readJSON 解析请求体到 v。
func readJSON(r *http.Request, v interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

// tokenFromRequest 从 Authorization: Bearer <token> 或 cookie 取令牌。
func tokenFromRequest(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	c, err := r.Cookie("session")
	if err == nil {
		return c.Value
	}
	return ""
}

// authMiddleware 校验登录并将 userID 注入请求上下文（用 Header 透传）。
func (s *Server) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := tokenFromRequest(r)
		userID, err := s.svc.Auth.Authenticate(token)
		if err != nil || userID == 0 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录或会话已过期"})
			return
		}
		r.Header.Set("X-User-ID", strconv.FormatInt(userID, 10))
		next(w, r)
	}
}

// userID 从请求头取当前用户 ID。
func userID(r *http.Request) int64 {
	s := r.Header.Get("X-User-ID")
	if s == "" {
		return 0
	}
	return parseID(s)
}

func parseID(s string) int64 {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// ---------- 路由注册 ----------

// Handler 返回根 HTTP 处理器（含 API 与静态资源）。
func (s *Server) Handler(staticDir string) http.Handler {
	mux := http.NewServeMux()

	// 认证类
	mux.HandleFunc("/api/register", s.handleRegister)
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/logout", s.authMiddleware(s.handleLogout))

	// 看板
	mux.HandleFunc("/api/boards", s.authMiddleware(s.handleBoards))
	mux.HandleFunc("/api/boards/", s.authMiddleware(s.handleBoardByID))

	// 任务
	mux.HandleFunc("/api/tasks", s.authMiddleware(s.handleTasks))
	mux.HandleFunc("/api/tasks/", s.authMiddleware(s.handleTaskByID))

	// 标签
	mux.HandleFunc("/api/tasks/tags", s.authMiddleware(s.handleAddTag))
	mux.HandleFunc("/api/tasks/tags/", s.authMiddleware(s.handleListTags))

	// 仪表盘
	mux.HandleFunc("/api/dashboard", s.authMiddleware(s.handleDashboard))

	// 实时事件流（SSE）
	mux.HandleFunc("/api/stream", s.authMiddleware(s.serveStream))

	// 活动流（拉取最近操作）
	mux.HandleFunc("/api/boards/activities", s.authMiddleware(s.handleActivities))
	mux.HandleFunc("/api/boards/share", s.authMiddleware(s.handleShare))
	mux.HandleFunc("/api/boards/share/", s.authMiddleware(s.handleShareByToken))

	// 只读分享（凭 token，无需登录）
	mux.HandleFunc("/share/", s.handleShareView)

	// 静态文件（前端页面）
	mux.Handle("/", http.FileServer(http.Dir(staticDir)))
	return mux
}

// ---------- 认证 handlers ----------

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "仅支持 POST"})
		return
	}
	var body struct {
		Username    string `json:"username"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	id, err := s.svc.Auth.Register(body.Username, body.Email, body.DisplayName, body.Password)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{"id": id, "message": "注册成功"})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "仅支持 POST"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	token, u, err := s.svc.Auth.Login(body.Username, body.Password)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(7 * 24 * time.Hour),
		HttpOnly: true,
	})
	writeJSON(w, http.StatusOK, map[string]interface{}{"token": token, "user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := tokenFromRequest(r)
	_ = s.svc.Auth.Logout(token)
	http.SetCookie(w, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]string{"message": "已登出"})
}

// ---------- 看板 handlers ----------

func (s *Server) handleBoards(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	switch r.Method {
	case http.MethodGet:
		boards, err := s.svc.Task.Boards(uid)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, boards)
	case http.MethodPost:
		var body struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		id, err := s.svc.Task.CreateBoard(uid, body.Name, body.Color)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]interface{}{"id": id, "message": "看板已创建"})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的方法"})
	}
}

func (s *Server) handleBoardByID(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	id := parseID(strings.TrimPrefix(r.URL.Path, "/api/boards/"))
	if id == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的看板 ID"})
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.svc.Task.DeleteBoard(uid, id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "已删除"})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的方法"})
}

// ---------- 任务 handlers ----------

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	switch r.Method {
	case http.MethodGet:
		boardID := parseID(r.URL.Query().Get("board"))
		status := r.URL.Query().Get("status")
		if boardID == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 board 参数"})
			return
		}
		tasks, err := s.svc.Task.Tasks(uid, boardID, status)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, tasks)
	case http.MethodPost:
		var body struct {
			BoardID     int64            `json:"board_id"`
			Title       string           `json:"title"`
			Description string           `json:"description"`
			Status      model.TaskStatus `json:"status"`
			Priority    int              `json:"priority"`
			DueDate     string           `json:"due_date"` // "2006-01-02"
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		var due *time.Time
		if body.DueDate != "" {
			if t, err := time.Parse("2006-01-02", body.DueDate); err == nil {
				due = &t
			}
		}
		id, err := s.svc.Task.CreateTask(uid, body.BoardID, body.Title, body.Description, body.Status, body.Priority, due)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]interface{}{"id": id, "message": "任务已创建"})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的方法"})
	}
}

func (s *Server) handleTaskByID(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	id := parseID(strings.TrimPrefix(r.URL.Path, "/api/tasks/"))
	if id == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的任务 ID"})
		return
	}
	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		var body struct {
			Title       string           `json:"title"`
			Description string           `json:"description"`
			Status      model.TaskStatus `json:"status"`
			Priority    int              `json:"priority"`
			DueDate     string           `json:"due_date"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		task := &model.Task{ID: id, Title: body.Title, Description: body.Description, Status: body.Status, Priority: body.Priority}
		if body.DueDate != "" {
			if t, err := time.Parse("2006-01-02", body.DueDate); err == nil {
				task.DueDate = &t
			}
		}
		if err := s.svc.Task.UpdateTask(uid, task); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "已更新"})
	case http.MethodDelete:
		if err := s.svc.Task.DeleteTask(uid, id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "已删除"})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的方法"})
	}
}

// ---------- 标签 handlers ----------

func (s *Server) handleAddTag(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "仅支持 POST"})
		return
	}
	uid := userID(r)
	var body struct {
		TaskID int64  `json:"task_id"`
		Name   string `json:"name"`
		Color  string `json:"color"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if err := s.svc.Task.AddTag(uid, body.TaskID, body.Name, body.Color); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "标签已添加"})
}

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	id := parseID(strings.TrimPrefix(r.URL.Path, "/api/tasks/tags/"))
	if id == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的任务 ID"})
		return
	}
	tags, err := s.svc.Task.TaskTags(uid, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

// ---------- 仪表盘 ----------

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	stats, err := s.svc.Task.Dashboard(uid)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
