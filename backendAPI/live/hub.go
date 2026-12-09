// Package live pushes newly completed blocks to open pages over Server-Sent
// Events (GET /live).
//
// One Hub per process follows the syncer's sync cursor. Each time the cursor
// moves, the hub reads the blocks whose ingestion completed, clears the route
// caches that depend on the chain head, and sends every new block to every
// open stream. A small ring of recent blocks lets a reconnecting page catch
// up from its Last-Event-ID.
//
// The hub works from state, never from individual change events: every
// wake-up reads the cursor and the hashes of the most recent heights, so a
// missed event, a stream restart or a reorg (the syncer moves the cursor back
// and re-ingests) all resolve the same way.
package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Block is the payload of one `event: block` message.
type Block struct {
	Number            int64    `json:"number"`
	Hash              string   `json:"hash"`
	Timestamp         int64    `json:"timestamp"`
	TxCount           int      `json:"txCount"`
	TxHashes          []string `json:"txHashes"`
	TxHashesTruncated bool     `json:"txHashesTruncated"`
}

// Head identifies the completed block at one height.
type Head struct {
	Number int64
	Hash   string
}

// Source reads the chain state the hub announces.
type Source interface {
	// Cursor returns the sync cursor: every block at or below it completed
	// ingestion.
	Cursor(ctx context.Context) (int64, error)
	// Heads returns the completed blocks with from <= number <= to, in
	// ascending order.
	Heads(ctx context.Context, from, to int64) ([]Head, error)
	// Blocks returns the completed blocks with the given numbers in ascending
	// order, each with at most maxTxHashes transaction hashes.
	Blocks(ctx context.Context, numbers []int64, maxTxHashes int) ([]Block, error)
}

// Watcher wakes the hub when the sync cursor may have moved.
type Watcher interface {
	// Watch calls notify whenever the cursor may have changed, until ctx ends.
	Watch(ctx context.Context, notify func())
	// Mode names how Watch currently learns about changes, for the logs.
	Mode() string
}

// Options tune a Hub. Zero fields take the defaults.
type Options struct {
	RingSize         int
	MaxTxHashes      int
	MaxStreams       int
	MaxStreamsPerKey int
	SubscriberBuffer int
	Heartbeat        time.Duration
	SafetyInterval   time.Duration
	ReconcileTimeout time.Duration
	WriteTimeout     time.Duration
}

const (
	DefaultRingSize         = 32
	DefaultMaxTxHashes      = 500
	DefaultMaxStreams       = 2000
	DefaultMaxStreamsPerKey = 50
	DefaultHeartbeat        = 20 * time.Second
	DefaultSafetyInterval   = 15 * time.Second
	DefaultReconcileTimeout = 10 * time.Second
	DefaultWriteTimeout     = 30 * time.Second
	statsLogInterval        = 10 * time.Minute
)

func (o Options) withDefaults() Options {
	if o.RingSize <= 0 {
		o.RingSize = DefaultRingSize
	}
	if o.MaxTxHashes <= 0 {
		o.MaxTxHashes = DefaultMaxTxHashes
	}
	if o.MaxStreams <= 0 {
		o.MaxStreams = DefaultMaxStreams
	}
	if o.MaxStreamsPerKey <= 0 {
		o.MaxStreamsPerKey = DefaultMaxStreamsPerKey
	}
	if o.SubscriberBuffer <= 0 {
		// Room for a full ring of catch-up blocks, so a burst after a syncer
		// pause never drops a healthy stream.
		o.SubscriberBuffer = o.RingSize + 8
	}
	if o.Heartbeat <= 0 {
		o.Heartbeat = DefaultHeartbeat
	}
	if o.SafetyInterval <= 0 {
		o.SafetyInterval = DefaultSafetyInterval
	}
	if o.ReconcileTimeout <= 0 {
		o.ReconcileTimeout = DefaultReconcileTimeout
	}
	if o.WriteTimeout <= 0 {
		o.WriteTimeout = DefaultWriteTimeout
	}
	return o
}

var (
	// ErrClosed refuses a stream while the process shuts down.
	ErrClosed = errors.New("live stream closed")
	// ErrTooManyStreams refuses a stream when the process-wide cap is reached.
	ErrTooManyStreams = errors.New("too many live streams")
	// ErrTooManyStreamsForClient refuses a stream when one client address
	// already holds its share.
	ErrTooManyStreamsForClient = errors.New("too many live streams from this address")
)

type announcement struct {
	block Block
	frame []byte
}

// Subscriber is one open stream. Its channel closes when the hub drops it
// (too slow, or shutting down).
type Subscriber struct {
	key string
	ch  chan []byte
}

// Frames delivers the SSE frames for this stream.
func (s *Subscriber) Frames() <-chan []byte { return s.ch }

// Hub fans completed blocks out to open streams.
type Hub struct {
	opts       Options
	source     Source
	onAnnounce func()

	wake      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	stopRun   context.CancelFunc
	runCtx    context.Context
	wg        sync.WaitGroup
	watcher   Watcher

	mu     sync.Mutex
	ring   []announcement // ascending by block number
	subs   map[*Subscriber]struct{}
	perKey map[string]int
	closed bool

	lastErrLog time.Time
}

// NewHub builds a hub. onAnnounce runs before each broadcast; the backend
// uses it to clear the route caches that depend on the chain head.
func NewHub(source Source, opts Options, onAnnounce func()) *Hub {
	runCtx, stop := context.WithCancel(context.Background())
	return &Hub{
		opts:       opts.withDefaults(),
		source:     source,
		onAnnounce: onAnnounce,
		wake:       make(chan struct{}, 1),
		done:       make(chan struct{}),
		runCtx:     runCtx,
		stopRun:    stop,
		subs:       make(map[*Subscriber]struct{}),
		perKey:     make(map[string]int),
	}
}

// Start fills the ring once, then follows the cursor in the background.
// watcher may be nil (the safety interval alone then drives updates).
func (h *Hub) Start(watcher Watcher) {
	h.watcher = watcher
	ctx, cancel := context.WithTimeout(h.runCtx, h.opts.ReconcileTimeout)
	h.reconcileAndLog(ctx)
	cancel()
	if watcher != nil {
		h.wg.Add(1)
		go func() {
			defer h.wg.Done()
			watcher.Watch(h.runCtx, h.Notify)
		}()
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		h.run()
	}()
}

// Notify asks the hub to re-read the cursor. It never blocks.
func (h *Hub) Notify() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *Hub) run() {
	safety := time.NewTicker(h.opts.SafetyInterval)
	defer safety.Stop()
	stats := time.NewTicker(statsLogInterval)
	defer stats.Stop()
	for {
		select {
		case <-h.done:
			return
		case <-stats.C:
			h.logStats()
			continue
		case <-h.wake:
		case <-safety.C:
		}
		ctx, cancel := context.WithTimeout(h.runCtx, h.opts.ReconcileTimeout)
		h.reconcileAndLog(ctx)
		cancel()
	}
}

func (h *Hub) logStats() {
	h.mu.Lock()
	streams := len(h.subs)
	var latest int64
	if n := len(h.ring); n > 0 {
		latest = h.ring[n-1].block.Number
	}
	h.mu.Unlock()
	mode := "none"
	if h.watcher != nil {
		mode = h.watcher.Mode()
	}
	log.Printf("live: %d streams, latest block %d, watch mode %s", streams, latest, mode)
}

func (h *Hub) reconcileAndLog(ctx context.Context) {
	if err := h.reconcile(ctx); err != nil && h.runCtx.Err() == nil {
		// One line a minute at most while the database is unreachable.
		if time.Since(h.lastErrLog) >= time.Minute {
			h.lastErrLog = time.Now()
			log.Printf("live: %v", err)
		}
	}
}

// reconcile brings the ring in line with the database and announces every
// block whose (number, hash) it has not announced yet.
func (h *Hub) reconcile(ctx context.Context) error {
	cursor, err := h.source.Cursor(ctx)
	if err != nil {
		return fmt.Errorf("read sync cursor: %w", err)
	}
	from := cursor - int64(h.opts.RingSize) + 1
	if from < 0 {
		from = 0
	}
	heads, err := h.source.Heads(ctx, from, cursor)
	if err != nil {
		return fmt.Errorf("read block heads %d-%d: %w", from, cursor, err)
	}

	h.mu.Lock()
	// Heights above the cursor were rolled back; their blocks are gone or no
	// longer complete. Forget them so their replacements are announced.
	h.dropAboveLocked(cursor)
	known := make(map[int64]string, len(h.ring))
	for _, a := range h.ring {
		known[a.block.Number] = a.block.Hash
	}
	firstFill := len(h.ring) == 0
	h.mu.Unlock()

	var fresh []int64
	for _, head := range heads {
		if known[head.Number] != head.Hash {
			fresh = append(fresh, head.Number)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	blocks, err := h.source.Blocks(ctx, fresh, h.opts.MaxTxHashes)
	if err != nil {
		return fmt.Errorf("read blocks: %w", err)
	}
	if len(blocks) == 0 {
		return nil
	}
	sort.Slice(blocks, func(i, j int) bool { return blocks[i].Number < blocks[j].Number })

	// Clear the caches first: a page that refetches on the announcement must
	// not get the previous block's answer.
	if h.onAnnounce != nil {
		h.onAnnounce()
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	for i, b := range blocks {
		a := announcement{block: b, frame: encodeFrame(b)}
		h.upsertLocked(a)
		// On the first fill (startup) only the newest block is news.
		if firstFill && i < len(blocks)-1 {
			continue
		}
		h.broadcastLocked(a.frame)
	}
	h.trimLocked()
	return nil
}

func (h *Hub) dropAboveLocked(cursor int64) {
	n := len(h.ring)
	for n > 0 && h.ring[n-1].block.Number > cursor {
		n--
	}
	h.ring = h.ring[:n]
}

func (h *Hub) upsertLocked(a announcement) {
	i := sort.Search(len(h.ring), func(i int) bool { return h.ring[i].block.Number >= a.block.Number })
	if i < len(h.ring) && h.ring[i].block.Number == a.block.Number {
		h.ring[i] = a
		return
	}
	h.ring = append(h.ring, announcement{})
	copy(h.ring[i+1:], h.ring[i:])
	h.ring[i] = a
}

func (h *Hub) trimLocked() {
	if extra := len(h.ring) - h.opts.RingSize; extra > 0 {
		h.ring = append(h.ring[:0], h.ring[extra:]...)
	}
}

func (h *Hub) broadcastLocked(frame []byte) {
	for s := range h.subs {
		select {
		case s.ch <- frame:
		default:
			// This stream cannot keep up. Drop it so the hub never waits on
			// one client; the page reconnects and catches up from the ring.
			h.removeLocked(s)
		}
	}
}

func (h *Hub) removeLocked(s *Subscriber) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	if h.perKey[s.key]--; h.perKey[s.key] <= 0 {
		delete(h.perKey, s.key)
	}
	close(s.ch)
}

// Subscribe registers a stream for the client key and returns the frames to
// send first: the blocks after lastEventID when the ring still holds them,
// otherwise the newest block.
func (h *Hub) Subscribe(key, lastEventID string) (*Subscriber, [][]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, ErrClosed
	}
	if len(h.subs) >= h.opts.MaxStreams {
		return nil, nil, ErrTooManyStreams
	}
	if h.perKey[key] >= h.opts.MaxStreamsPerKey {
		return nil, nil, ErrTooManyStreamsForClient
	}
	s := &Subscriber{key: key, ch: make(chan []byte, h.opts.SubscriberBuffer)}
	h.subs[s] = struct{}{}
	h.perKey[key]++
	return s, h.replayLocked(lastEventID), nil
}

func (h *Hub) replayLocked(lastEventID string) [][]byte {
	if len(h.ring) == 0 {
		return nil
	}
	newest := h.ring[len(h.ring)-1]
	last, err := strconv.ParseInt(strings.TrimSpace(lastEventID), 10, 64)
	if err != nil || last < h.ring[0].block.Number-1 || last > newest.block.Number {
		// No usable position (first connect, a gap wider than the ring, or a
		// height that was rolled back): send the newest block. Pages run
		// their own status check on every connect, which covers the rest.
		return [][]byte{newest.frame}
	}
	var frames [][]byte
	for _, a := range h.ring {
		if a.block.Number > last {
			frames = append(frames, a.frame)
		}
	}
	return frames
}

// Unsubscribe removes a stream. Safe to call after the hub dropped it.
func (h *Hub) Unsubscribe(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(s)
}

// Done closes when the hub shuts down.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Close ends every stream and stops following the cursor. Call it before
// http.Server.Shutdown so open streams do not hold the shutdown.
func (h *Hub) Close() {
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		for s := range h.subs {
			h.removeLocked(s)
		}
		h.mu.Unlock()
		close(h.done)
		h.stopRun()
		finished := make(chan struct{})
		go func() {
			h.wg.Wait()
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			log.Printf("live: background work still running 5 s after close")
		}
	})
}

// Streams returns the number of open streams.
func (h *Hub) Streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

func encodeFrame(b Block) []byte {
	if b.TxHashes == nil {
		b.TxHashes = []string{}
	}
	data, err := json.Marshal(b)
	if err != nil {
		// Block holds only strings, numbers and a bool; Marshal cannot fail.
		panic(err)
	}
	var buf bytes.Buffer
	buf.Grow(len(data) + 40)
	fmt.Fprintf(&buf, "id: %d\nevent: block\ndata: %s\n\n", b.Number, data)
	return buf.Bytes()
}

// ClientKey groups streams per client address for the per-client cap. IPv6
// clients are grouped by their /64, the block one subscriber usually holds,
// so rotating addresses inside it gains nothing.
func ClientKey(ip string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return addr.String()
	}
	return prefix.String()
}
