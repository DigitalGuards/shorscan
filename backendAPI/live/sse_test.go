package live

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type sseEvent struct {
	id, event, data, comment, retry string
}

func newStreamServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/live", func(c *gin.Context) { h.ServeStream(c.Writer, c.Request, c.ClientIP()) })
	srv := httptest.NewUnstartedServer(router)
	// Production sets both; the stream must outlive them.
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

func openStream(t *testing.T, url, lastEventID string) (*http.Response, <-chan sseEvent) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	events := make(chan sseEvent, 64)
	go func() {
		defer close(events)
		reader := bufio.NewReader(resp.Body)
		var ev sseEvent
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\n")
			switch {
			case line == "":
				if ev != (sseEvent{}) {
					events <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, ":"):
				ev.comment = strings.TrimSpace(strings.TrimPrefix(line, ":"))
			case strings.HasPrefix(line, "id: "):
				ev.id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				ev.event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.data = strings.TrimPrefix(line, "data: ")
			case strings.HasPrefix(line, "retry: "):
				ev.retry = strings.TrimPrefix(line, "retry: ")
			}
		}
	}()
	return resp, events
}

func nextBlock(t *testing.T, events <-chan sseEvent) (string, Block) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("stream ended")
			}
			if ev.event != "block" {
				continue
			}
			var b Block
			if err := json.Unmarshal([]byte(ev.data), &b); err != nil {
				t.Fatal(err)
			}
			return ev.id, b
		case <-deadline:
			t.Fatal("no block event within 2 s")
		}
	}
}

func chainWith(n int64) *fakeChain {
	chain := newFakeChain()
	for i := int64(1); i <= n; i++ {
		chain.put(i, "0xa")
	}
	chain.setCursor(n)
	return chain
}

func TestStreamHeadersOpeningAndBlocks(t *testing.T) {
	chain := chainWith(2)
	h := NewHub(chain, Options{}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	resp, events := openStream(t, srv.URL+"/live", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for header, want := range map[string]string{
		"Content-Type":      "text/event-stream; charset=utf-8",
		"Cache-Control":     "no-cache, no-transform",
		"X-Accel-Buffering": "no",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("%s = %q, want %q", header, got, want)
		}
	}
	if opening := <-events; opening.retry != "5000" || opening.comment == "" {
		t.Fatalf("opening event %+v", opening)
	}
	if id, b := nextBlock(t, events); id != "2" || b.Number != 2 {
		t.Fatalf("first block id %s number %d, want the newest (2)", id, b.Number)
	}
	chain.put(3, "0xa3", "0xt")
	chain.setCursor(3)
	mustReconcile(t, h)
	if id, b := nextBlock(t, events); id != "3" || b.Hash != "0xa3" || len(b.TxHashes) != 1 {
		t.Fatalf("live block id %s %+v", id, b)
	}
}

func TestStreamOutlivesServerTimeouts(t *testing.T) {
	chain := chainWith(1)
	h := NewHub(chain, Options{Heartbeat: time.Hour}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	_, events := openStream(t, srv.URL+"/live", "")
	nextBlock(t, events)
	time.Sleep(600 * time.Millisecond) // three times the server's read and write timeouts
	chain.put(2, "0xa")
	chain.setCursor(2)
	mustReconcile(t, h)
	if _, b := nextBlock(t, events); b.Number != 2 {
		t.Fatalf("got %d, want 2", b.Number)
	}
}

func TestStreamHeartbeat(t *testing.T) {
	h := NewHub(chainWith(1), Options{Heartbeat: 30 * time.Millisecond}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	_, events := openStream(t, srv.URL+"/live", "")
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("stream ended")
			}
			if ev.comment == "ping" {
				return
			}
		case <-deadline:
			t.Fatal("no heartbeat within 2 s")
		}
	}
}

func TestStreamReplaysAfterLastEventID(t *testing.T) {
	h := NewHub(chainWith(5), Options{}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	_, events := openStream(t, srv.URL+"/live", "3")
	for _, want := range []int64{4, 5} {
		if _, b := nextBlock(t, events); b.Number != want {
			t.Fatalf("replayed %d, want %d", b.Number, want)
		}
	}
}

func TestStreamRefusedOverTheClientCap(t *testing.T) {
	h := NewHub(chainWith(1), Options{MaxStreamsPerKey: 1}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	_, events := openStream(t, srv.URL+"/live", "")
	nextBlock(t, events)
	resp, err := http.Get(srv.URL + "/live")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("second stream: status %d Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body["error"] == "" {
		t.Fatalf("refusal body %v, %v", body, err)
	}
}

func TestStreamEndsWhenTheHubCloses(t *testing.T) {
	h := NewHub(chainWith(1), Options{}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	_, events := openStream(t, srv.URL+"/live", "")
	nextBlock(t, events)
	h.Close()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("stream still open 2 s after the hub closed")
		}
	}
}

func TestStreamReleasesItsSlotWhenTheClientLeaves(t *testing.T) {
	h := NewHub(chainWith(1), Options{Heartbeat: 20 * time.Millisecond}, nil)
	mustReconcile(t, h)
	srv := newStreamServer(t, h)
	resp, events := openStream(t, srv.URL+"/live", "")
	nextBlock(t, events)
	if n := h.Streams(); n != 1 {
		t.Fatalf("%d streams open, want 1", n)
	}
	resp.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for h.Streams() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("stream slot not released 2 s after the client left")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
