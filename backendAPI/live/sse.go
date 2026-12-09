package live

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// streamOpening opens every stream: a comment, so proxies and the browser see
// bytes at once, and a reconnect delay for clients that rely on the browser's
// own EventSource retry.
var streamOpening = []byte(": live blocks\nretry: 5000\n\n")

var heartbeatFrame = []byte(": ping\n\n")

// ServeStream serves one GET /live request as a Server-Sent Events stream.
// clientIP is the caller's address as the trusted proxy chain reports it.
func (h *Hub) ServeStream(w http.ResponseWriter, r *http.Request, clientIP string) {
	sub, initial, err := h.Subscribe(ClientKey(clientIP), r.Header.Get("Last-Event-ID"))
	if err != nil {
		writeRefusal(w, err)
		return
	}
	defer h.Unsubscribe(sub)

	rc := http.NewResponseController(w)
	// Go's server clears the read deadline once it starts watching for the
	// client to hang up; clearing it here too keeps the stream safe from the
	// server's ReadTimeout should that ever change. The server's WriteTimeout
	// does apply, so every write below sets its own deadline.
	_ = rc.SetReadDeadline(time.Time{})

	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(frame []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(h.opts.WriteTimeout))
		if _, err := w.Write(frame); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	if !write(streamOpening) {
		return
	}
	for _, frame := range initial {
		if !write(frame) {
			return
		}
	}

	heartbeat := time.NewTicker(h.opts.Heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.done:
			return
		case frame, ok := <-sub.Frames():
			if !ok {
				return
			}
			if !write(frame) {
				return
			}
		case <-heartbeat.C:
			if !write(heartbeatFrame) {
				return
			}
		}
	}
}

func writeRefusal(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	if errors.Is(err, ErrTooManyStreamsForClient) {
		status = http.StatusTooManyRequests
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "60")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
