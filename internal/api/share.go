package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// handleActivities 返回某看板最近的活动流。?board=ID&limit=N
func (s *Server) handleActivities(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	boardID := parseID(r.URL.Query().Get("board"))
	if boardID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 board 参数"})
		return
	}
	b, err := s.svc.Task.GetBoard(uid, boardID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if b == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "无权访问该看板"})
		return
	}
	limit := parseID(r.URL.Query().Get("limit"))
	acts, err := s.svc.Activity.Recent(boardID, int(limit))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, acts)
}

// handleShare 生成或关闭某看板的只读分享链接。POST {board, enable} 或 DELETE {board}。
func (s *Server) handleShare(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	switch r.Method {
	case http.MethodPost:
		var body struct {
			Board  int64 `json:"board"`
			Enable bool  `json:"enable"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		b, err := s.svc.Task.GetBoard(uid, body.Board)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if b == nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "无权访问该看板"})
			return
		}
		token := ""
		if body.Enable {
			token = newShareToken()
		}
		if err := s.svc.Task.SetShare(body.Board, token); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"share_token": token})
	case http.MethodDelete:
		var body struct {
			Board int64 `json:"board"`
		}
		if err := readJSON(r, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		if err := s.svc.Task.SetShare(body.Board, ""); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"message": "分享已关闭"})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的方法"})
	}
}

// handleShareByToken 查询/刷新某个分享 token（便于前端展示当前链接）。GET /api/boards/share/{token}
func (s *Server) handleShareByToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "仅支持 GET"})
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/api/boards/share/")
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 token"})
		return
	}
	b, err := s.svc.Task.GetBoardByShareToken(token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if b == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "分享不存在或已关闭"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"board_id": b.ID, "name": b.Name})
}

// handleShareView 凭分享 token 返回看板及其任务的只读快照（无需登录）。
func (s *Server) handleShareView(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/share/")
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少分享 token"})
		return
	}
	b, err := s.svc.Task.GetBoardByShareToken(token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if b == nil {
		http.NotFound(w, r)
		return
	}
	// 只读快照：返回看板 + 任务，不暴露任何写接口
	tasks, err := s.svc.Task.TasksByBoard(b.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"board":     b,
		"tasks":     tasks,
		"read_only": true,
	})
}

// newShareToken 生成一个不可猜测的分享 token（16 字节十六进制）。
func newShareToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// 极不可能失败，退化为时间相关串（安全性弱但能跑）
		return "tk-" + tokenFallback()
	}
	return hex.EncodeToString(b)
}

// tokenFallback 仅在随机数源不可用时兜底，保证接口不崩。
func tokenFallback() string {
	return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000")))
}
