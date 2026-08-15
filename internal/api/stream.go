package api

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"
)

// Event 是推送给前端的实时消息。type 用来让前端区分"任务变了"还是"活动流新增"。
type Event struct {
	Type string      `json:"type"` // "tasks_changed" | "activity"
	Data interface{} `json:"data"`
}

// SSEHub 按看板 ID 维护订阅者，写操作发生时广播给该看板的所有在线连接。
// 看板类应用最常见的协作场景：A 改了任务，B 的页面不用刷新就能看到。
type SSEHub struct {
	mu          sync.RWMutex
	subscribers map[int64]map[chan Event]struct{}
}

// NewSSEHub 构造广播器。
func NewSSEHub() *SSEHub {
	return &SSEHub{subscribers: make(map[int64]map[chan Event]struct{})}
}

// Subscribe 注册一个订阅通道，返回该通道；调用方负责在读完后调用 Unsubscribe。
func (h *SSEHub) Subscribe(boardID int64) chan Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan Event, 16)
	if h.subscribers[boardID] == nil {
		h.subscribers[boardID] = make(map[chan Event]struct{})
	}
	h.subscribers[boardID][ch] = struct{}{}
	return ch
}

// Unsubscribe 取消订阅并关闭通道。
func (h *SSEHub) Unsubscribe(boardID int64, ch chan Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs := h.subscribers[boardID]; subs != nil {
		if _, ok := subs[ch]; ok {
			delete(subs, ch)
			close(ch)
		}
		if len(subs) == 0 {
			delete(h.subscribers, boardID)
		}
	}
}

// Broadcast 向某看板的所有订阅者推送一条事件（发送失败/阻塞直接丢弃，不拖慢主流程）。
func (h *SSEHub) Broadcast(boardID int64, ev Event) {
	h.mu.RLock()
	subs := h.subscribers[boardID]
	// 拷贝一份通道列表，避免持锁过久；带超时防止某个慢客户端卡住广播。
	snapshot := make([]chan Event, 0, len(subs))
	for ch := range subs {
		snapshot = append(snapshot, ch)
	}
	h.mu.RUnlock()
	for _, ch := range snapshot {
		select {
		case ch <- ev:
		case <-time.After(200 * time.Millisecond):
			log.Println("SSE 广播超时，丢弃一个事件")
		}
	}
}

// serveStream 处理 SSE 长连接：认证后按看板订阅，持续把事件推给前端。
func (s *Server) serveStream(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	boardID := parseID(r.URL.Query().Get("board"))
	if boardID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 board 参数"})
		return
	}
	// 确认该用户确实拥有这个看板（复用业务校验）。
	b, err := s.svc.Task.GetBoard(uid, boardID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if b == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "无权订阅该看板"})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "服务器不支持流式响应"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := s.hub.Subscribe(boardID)
	defer s.hub.Unsubscribe(boardID, ch)

	// 先发个 hello，让前端确认连接已建立
	_ = writeSSE(w, flusher, Event{Type: "connected", Data: map[string]int64{"board": boardID}})

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if err := writeSSE(w, flusher, ev); err != nil {
				return
			}
		}
	}
}

// writeSSE 按 SSE 格式写一条事件并刷新。
func writeSSE(w http.ResponseWriter, f http.Flusher, ev Event) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte("data: "))
	if err != nil {
		return err
	}
	if _, err = w.Write(b); err != nil {
		return err
	}
	if _, err = w.Write([]byte("\n\n")); err != nil {
		return err
	}
	f.Flush()
	return nil
}
