package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const sseReplayCap = 512

// SSEEvent represents an outgoing Server-Sent Event frame.
type SSEEvent struct {
	Topic  string
	Region string
	Data   any
}

type sseReplayEntry struct {
	id     int64
	topic  string
	region string
	frame  string
}

type sseClient struct {
	ch       chan string
	regionID string
	topics   map[string]bool
}

// SSEBroker fans out tick, shock, and news events with monotonic IDs and replay buffer
// so clients reconnecting across reverse-proxy/relay deadlines do not lose frames.
type SSEBroker struct {
	mu      sync.RWMutex
	clients map[*sseClient]struct{}
	nextID  int64
	ring    []sseReplayEntry
}

func NewSSEBroker() *SSEBroker {
	return &SSEBroker{
		clients: make(map[*sseClient]struct{}),
		ring:    make([]sseReplayEntry, 0, sseReplayCap),
	}
}

func (b *SSEBroker) ClientCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.clients)
}

// Publish assigns a monotonic sequence ID, appends to the replay ring, and broadcasts to matching clients.
func (b *SSEBroker) Publish(ev SSEEvent) {
	raw, err := json.Marshal(ev.Data)
	if err != nil {
		return
	}

	b.mu.Lock()
	b.nextID++
	id := b.nextID
	frame := fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", id, ev.Topic, string(raw))
	if len(b.ring) >= sseReplayCap {
		copy(b.ring, b.ring[1:])
		b.ring[len(b.ring)-1] = sseReplayEntry{id: id, topic: ev.Topic, region: ev.Region, frame: frame}
	} else {
		b.ring = append(b.ring, sseReplayEntry{id: id, topic: ev.Topic, region: ev.Region, frame: frame})
	}
	for c := range b.clients {
		if len(c.topics) > 0 && !c.topics[ev.Topic] {
			continue
		}
		if c.regionID != "" && ev.Region != "" && ev.Region != c.regionID {
			continue
		}
		select {
		case c.ch <- frame:
		default:
			// Drop frame for slow client to protect simulation loop.
		}
	}
	b.mu.Unlock()
}

func parseLastEventID(r *http.Request) int64 {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// ServeHTTP streams SSE events with optional ?region_id=, ?topics=tick,shock,news, and Last-Event-ID replay.
func (b *SSEBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	topics := make(map[string]bool)
	if rawTopics := strings.TrimSpace(r.URL.Query().Get("topics")); rawTopics != "" {
		for _, t := range strings.Split(rawTopics, ",") {
			if tt := strings.TrimSpace(t); tt != "" {
				topics[tt] = true
			}
		}
	}

	regionID := strings.TrimSpace(r.URL.Query().Get("region_id"))
	lastID := parseLastEventID(r)

	cl := &sseClient{
		ch:       make(chan string, 64),
		regionID: regionID,
		topics:   topics,
	}

	var missed []string
	b.mu.Lock()
	if lastID > 0 {
		for _, entry := range b.ring {
			if entry.id <= lastID {
				continue
			}
			if len(topics) > 0 && !topics[entry.topic] {
				continue
			}
			if regionID != "" && entry.region != "" && entry.region != regionID {
				continue
			}
			missed = append(missed, entry.frame)
		}
	}
	b.clients[cl] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.clients, cl)
		b.mu.Unlock()
	}()

	_, _ = fmt.Fprintf(w, "retry: 3000\n: connected\n\n")
	for _, f := range missed {
		_, _ = w.Write([]byte(f))
	}
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-cl.ch:
			_, _ = w.Write([]byte(msg))
			flusher.Flush()
		case <-keepalive.C:
			_, _ = w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		}
	}
}
