package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bidflow/internal/model"
	"bidflow/internal/service"
	"bidflow/internal/sse"
	"bidflow/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	sseMaxReplayEvents = 100
	sseHeartbeatPeriod = 15 * time.Second
)

type SSEHandler struct {
	instanceID string
	hub        *sse.Hub
	events     *store.EventStore
	auctions   *service.AuctionService
}

func NewSSEHandler(instanceID string, hub *sse.Hub, events *store.EventStore, auctions *service.AuctionService) *SSEHandler {
	return &SSEHandler{
		instanceID: instanceID,
		hub:        hub,
		events:     events,
		auctions:   auctions,
	}
}

// Stream 处理 GET /api/auctions/:id/events：
// 严格遵循「先登记本机有界订阅队列 → 再按 Last-Event-ID / after 从 MySQL 补发 → 切换实时流」顺序，
// 保证首屏快照与实时流之间绝不漏事件。
func (h *SSEHandler) Stream(c *gin.Context) {
	auctionID, err := h.auctions.ResolvePublicID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, model.ErrNotFound)
		return
	}

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		writeError(c, fmt.Errorf("streaming unsupported"))
		return
	}

	afterSeq := parseAfterSeq(c)

	// 1. 先登记到本机场次 Hub，确保补发期间产生的新实时事件不会丢失。
	sub := h.hub.Subscribe(auctionID)
	defer h.hub.Unsubscribe(auctionID, sub)

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	// 立即写一条注释帧并 Flush，让浏览器 EventSource.onopen 立刻触发。
	_, _ = fmt.Fprintf(c.Writer, ": connected instance=%s\n\n", h.instanceID)
	flusher.Flush()

	// 2. 若客户端携带游标（Last-Event-ID 或 ?after=），先从 MySQL 按 seq 升序补发缺失事件。
	lastSentSeq := afterSeq
	if afterSeq > 0 && h.events != nil {
		missed, err := h.events.ListEventsAfter(c.Request.Context(), auctionID, afterSeq, sseMaxReplayEvents+1)
		if err != nil {
			writeSSEFrame(c.Writer, sse.Frame{Event: "resync", Data: []byte(`{"reason":"replay_error"}`)})
			flusher.Flush()
		} else if len(missed) > sseMaxReplayEvents {
			// 落后过多超出续传上限，通知前端直接重读首屏快照。
			writeSSEFrame(c.Writer, sse.Frame{Event: "resync", Data: []byte(`{"reason":"replay_overflow"}`)})
			flusher.Flush()
		} else {
			for _, ev := range missed {
				writeSSEFrame(c.Writer, sse.Frame{
					ID:    strconv.FormatUint(ev.Seq, 10),
					Seq:   ev.Seq,
					Event: string(ev.EventType),
					Data:  ev.Payload,
				})
				lastSentSeq = ev.Seq
			}
			if len(missed) > 0 {
				flusher.Flush()
			}
		}
	}

	// 3. 进入实时流与心跳保活循环。
	heartbeat := time.NewTicker(sseHeartbeatPeriod)
	defer heartbeat.Stop()

	reqDone := c.Request.Context().Done()
	for {
		select {
		case <-reqDone:
			return
		case frame, open := <-sub.C():
			if !open {
				return
			}
			// 补发期间可能已发送过同一 seq，这里严格按 seq 去重。
			if frame.Seq > 0 && frame.Seq <= lastSentSeq {
				continue
			}
			writeSSEFrame(c.Writer, frame)
			if frame.Seq > lastSentSeq {
				lastSentSeq = frame.Seq
			}
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func parseAfterSeq(c *gin.Context) uint64 {
	raw := strings.TrimSpace(c.GetHeader("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(c.Query("after"))
	}
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func writeSSEFrame(w http.ResponseWriter, frame sse.Frame) {
	if frame.ID != "" {
		_, _ = fmt.Fprintf(w, "id: %s\n", frame.ID)
	}
	if frame.Event != "" {
		_, _ = fmt.Fprintf(w, "event: %s\n", frame.Event)
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", frame.Data)
}
