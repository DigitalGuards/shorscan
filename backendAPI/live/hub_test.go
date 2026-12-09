package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeChain struct {
	mu     sync.Mutex
	cursor int64
	blocks map[int64]Block
}

func newFakeChain() *fakeChain { return &fakeChain{blocks: map[int64]Block{}} }

func (f *fakeChain) put(n int64, hash string, txs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blocks[n] = Block{Number: n, Hash: hash, Timestamp: 1_700_000_000 + n, TxCount: len(txs), TxHashes: append([]string{}, txs...)}
}

func (f *fakeChain) remove(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.blocks, n)
}

func (f *fakeChain) setCursor(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cursor = n
}

func (f *fakeChain) Cursor(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cursor, nil
}

func (f *fakeChain) Heads(_ context.Context, from, to int64) ([]Head, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var heads []Head
	for n := from; n <= to; n++ {
		if b, ok := f.blocks[n]; ok {
			heads = append(heads, Head{Number: n, Hash: b.Hash})
		}
	}
	return heads, nil
}

func (f *fakeChain) Blocks(_ context.Context, numbers []int64, maxTxHashes int) ([]Block, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Block
	for _, n := range numbers {
		b, ok := f.blocks[n]
		if !ok {
			continue
		}
		if len(b.TxHashes) > maxTxHashes {
			b.TxHashes = b.TxHashes[:maxTxHashes]
			b.TxHashesTruncated = true
		}
		out = append(out, b)
	}
	return out, nil
}

func decodeFrame(t *testing.T, frame []byte) (string, Block) {
	t.Helper()
	var id, event, data string
	for _, line := range strings.Split(strings.TrimRight(string(frame), "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
	if event != "block" {
		t.Fatalf("frame %q has event %q, want block", frame, event)
	}
	var b Block
	if err := json.Unmarshal([]byte(data), &b); err != nil {
		t.Fatalf("frame data %q: %v", data, err)
	}
	return id, b
}

func receive(t *testing.T, s *Subscriber) Block {
	t.Helper()
	select {
	case frame, ok := <-s.Frames():
		if !ok {
			t.Fatal("stream was dropped")
		}
		_, b := decodeFrame(t, frame)
		return b
	case <-time.After(2 * time.Second):
		t.Fatal("no frame within 2 s")
	}
	return Block{}
}

func expectNothing(t *testing.T, s *Subscriber) {
	t.Helper()
	select {
	case frame, ok := <-s.Frames():
		if ok {
			_, b := decodeFrame(t, frame)
			t.Fatalf("unexpected block %d %s", b.Number, b.Hash)
		}
		t.Fatal("stream was dropped")
	case <-time.After(30 * time.Millisecond):
	}
}

func numbersOf(t *testing.T, frames [][]byte) []int64 {
	t.Helper()
	var out []int64
	for _, f := range frames {
		_, b := decodeFrame(t, f)
		out = append(out, b.Number)
	}
	return out
}

func mustReconcile(t *testing.T, h *Hub) {
	t.Helper()
	if err := h.reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHubAnnouncesEachNewBlockInOrder(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa1")
	chain.put(2, "0xa2")
	chain.setCursor(2)
	h := NewHub(chain, Options{}, nil)
	mustReconcile(t, h)
	sub, initial, err := h.Subscribe("k", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := numbersOf(t, initial); len(got) != 1 || got[0] != 2 {
		t.Fatalf("first frames %v, want the newest block [2]", got)
	}

	chain.put(3, "0xa3", "0xt1", "0xt2")
	chain.put(4, "0xa4")
	chain.setCursor(4)
	mustReconcile(t, h)
	b3 := receive(t, sub)
	if b3.Number != 3 || b3.Hash != "0xa3" || b3.TxCount != 2 || len(b3.TxHashes) != 2 || b3.TxHashes[0] != "0xt1" {
		t.Fatalf("block 3 announced as %+v", b3)
	}
	if b4 := receive(t, sub); b4.Number != 4 || b4.TxHashes == nil {
		t.Fatalf("block 4 announced as %+v (txHashes must be [] when empty)", b4)
	}
	expectNothing(t, sub)

	// A block above the cursor has not completed ingestion yet.
	chain.put(5, "0xa5")
	mustReconcile(t, h)
	expectNothing(t, sub)
	chain.setCursor(5)
	mustReconcile(t, h)
	if b := receive(t, sub); b.Number != 5 {
		t.Fatalf("got block %d, want 5", b.Number)
	}
}

func TestHubFrameFormat(t *testing.T) {
	frame := encodeFrame(Block{Number: 7, Hash: "0xab", Timestamp: 99})
	want := "id: 7\nevent: block\ndata: {\"number\":7,\"hash\":\"0xab\",\"timestamp\":99,\"txCount\":0,\"txHashes\":[],\"txHashesTruncated\":false}\n\n"
	if string(frame) != want {
		t.Fatalf("frame\n%q\nwant\n%q", frame, want)
	}
}

func TestHubClearsCachesBeforeBroadcast(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa1")
	chain.setCursor(1)
	var sub *Subscriber
	clears := 0
	h := NewHub(chain, Options{}, func() {
		clears++
		if sub != nil && len(sub.ch) != 0 {
			t.Error("a block was sent before the caches were cleared")
		}
	})
	mustReconcile(t, h)
	var err error
	if sub, _, err = h.Subscribe("k", ""); err != nil {
		t.Fatal(err)
	}
	clears = 0
	mustReconcile(t, h)
	if clears != 0 {
		t.Fatalf("caches cleared %d times with no new block", clears)
	}
	chain.put(2, "0xa2")
	chain.setCursor(2)
	mustReconcile(t, h)
	if clears != 1 {
		t.Fatalf("caches cleared %d times for one new block, want 1", clears)
	}
	receive(t, sub)
}

func TestHubFirstFillSendsOnlyTheNewestBlock(t *testing.T) {
	chain := newFakeChain()
	h := NewHub(chain, Options{}, nil)
	sub, initial, err := h.Subscribe("k", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(initial) != 0 {
		t.Fatalf("empty hub sent %d frames", len(initial))
	}
	for n := int64(1); n <= 3; n++ {
		chain.put(n, "0xa")
	}
	chain.setCursor(3)
	mustReconcile(t, h)
	if b := receive(t, sub); b.Number != 3 {
		t.Fatalf("first fill sent block %d, want only 3", b.Number)
	}
	expectNothing(t, sub)
	_, replay, _ := h.Subscribe("k2", "1")
	if got := numbersOf(t, replay); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("ring replay after 1 = %v, want [2 3]", got)
	}
}

func TestHubReplayFromLastEventID(t *testing.T) {
	chain := newFakeChain()
	for n := int64(1); n <= 5; n++ {
		chain.put(n, "0xa")
	}
	chain.setCursor(5)
	h := NewHub(chain, Options{}, nil)
	mustReconcile(t, h)
	cases := []struct {
		lastID string
		want   []int64
	}{
		{"", []int64{5}},
		{"3", []int64{4, 5}},
		{" 3 ", []int64{4, 5}},
		{"0", []int64{1, 2, 3, 4, 5}},
		{"-4", []int64{5}},
		{"garbage", []int64{5}},
		{"5", nil},
		{"9", []int64{5}},
	}
	for _, tc := range cases {
		_, frames, err := h.Subscribe("k-"+tc.lastID, tc.lastID)
		if err != nil {
			t.Fatal(err)
		}
		got := numbersOf(t, frames)
		if len(got) != len(tc.want) {
			t.Fatalf("Last-Event-ID %q replayed %v, want %v", tc.lastID, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("Last-Event-ID %q replayed %v, want %v", tc.lastID, got, tc.want)
			}
		}
	}
}

func TestHubReannouncesAReplacedBlockOnce(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa1")
	chain.put(2, "0xa2")
	chain.setCursor(2)
	h := NewHub(chain, Options{}, nil)
	mustReconcile(t, h)
	sub, _, _ := h.Subscribe("k", "")

	chain.put(2, "0xb2", "0xtx")
	mustReconcile(t, h)
	if b := receive(t, sub); b.Number != 2 || b.Hash != "0xb2" || b.TxCount != 1 {
		t.Fatalf("replacement announced as %+v", b)
	}
	mustReconcile(t, h)
	expectNothing(t, sub)
}

func TestHubForgetsRolledBackHeights(t *testing.T) {
	chain := newFakeChain()
	for n := int64(1); n <= 5; n++ {
		chain.put(n, "0xa")
	}
	chain.setCursor(5)
	h := NewHub(chain, Options{}, nil)
	mustReconcile(t, h)
	sub, _, _ := h.Subscribe("k", "")

	// The syncer rolls back to 3, then re-ingests 4 and 5 on the new branch.
	chain.remove(4)
	chain.remove(5)
	chain.setCursor(3)
	mustReconcile(t, h)
	expectNothing(t, sub)
	chain.put(4, "0xb4")
	chain.put(5, "0xa")
	chain.setCursor(5)
	mustReconcile(t, h)
	if b := receive(t, sub); b.Number != 4 || b.Hash != "0xb4" {
		t.Fatalf("got %+v, want the new block 4", b)
	}
	if b := receive(t, sub); b.Number != 5 {
		t.Fatalf("got %+v, want block 5 again after the rollback", b)
	}
}

func TestHubCatchUpKeepsOnlyTheRing(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa")
	chain.setCursor(1)
	h := NewHub(chain, Options{RingSize: 4}, nil)
	mustReconcile(t, h)
	sub, _, _ := h.Subscribe("k", "")
	for n := int64(2); n <= 20; n++ {
		chain.put(n, "0xa")
	}
	chain.setCursor(20)
	mustReconcile(t, h)
	for want := int64(17); want <= 20; want++ {
		if b := receive(t, sub); b.Number != want {
			t.Fatalf("catch-up sent %d, want %d", b.Number, want)
		}
	}
	expectNothing(t, sub)
	h.mu.Lock()
	ringLen := len(h.ring)
	h.mu.Unlock()
	if ringLen != 4 {
		t.Fatalf("ring holds %d blocks, want 4", ringLen)
	}
}

func TestHubDropsAStreamThatCannotKeepUp(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa")
	chain.setCursor(1)
	h := NewHub(chain, Options{SubscriberBuffer: 1}, nil)
	mustReconcile(t, h)
	sub, _, _ := h.Subscribe("k", "")
	chain.put(2, "0xa")
	chain.put(3, "0xa")
	chain.setCursor(3)
	mustReconcile(t, h)
	if _, ok := <-sub.Frames(); !ok {
		t.Fatal("first frame missing")
	}
	if _, ok := <-sub.Frames(); ok {
		t.Fatal("slow stream was kept")
	}
	if n := h.Streams(); n != 0 {
		t.Fatalf("%d streams left, want 0", n)
	}
	h.Unsubscribe(sub) // a late unsubscribe after a drop is harmless
}

func TestHubStreamCaps(t *testing.T) {
	h := NewHub(newFakeChain(), Options{MaxStreams: 3, MaxStreamsPerKey: 2}, nil)
	a1, _, err := h.Subscribe("a", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Subscribe("a", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Subscribe("a", ""); !errors.Is(err, ErrTooManyStreamsForClient) {
		t.Fatalf("third stream for one client: %v", err)
	}
	if _, _, err := h.Subscribe("b", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Subscribe("c", ""); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("stream over the process cap: %v", err)
	}
	h.Unsubscribe(a1)
	if _, _, err := h.Subscribe("a", ""); err != nil {
		t.Fatalf("slot not released after unsubscribe: %v", err)
	}
}

func TestHubCloseEndsStreamsAndRefusesNewOnes(t *testing.T) {
	h := NewHub(newFakeChain(), Options{}, nil)
	sub, _, _ := h.Subscribe("k", "")
	h.Close()
	if _, ok := <-sub.Frames(); ok {
		t.Fatal("stream still open after close")
	}
	select {
	case <-h.Done():
	default:
		t.Fatal("Done not closed")
	}
	if _, _, err := h.Subscribe("k", ""); !errors.Is(err, ErrClosed) {
		t.Fatalf("subscribe after close: %v", err)
	}
	h.Close()
}

func TestHubStartFillsAndFollowsNotifications(t *testing.T) {
	chain := newFakeChain()
	chain.put(1, "0xa")
	chain.setCursor(1)
	h := NewHub(chain, Options{SafetyInterval: time.Hour}, nil)
	h.Start(nil)
	defer h.Close()
	sub, initial, _ := h.Subscribe("k", "")
	if got := numbersOf(t, initial); len(got) != 1 || got[0] != 1 {
		t.Fatalf("Start did not fill the ring: %v", got)
	}
	chain.put(2, "0xa")
	chain.setCursor(2)
	h.Notify()
	if b := receive(t, sub); b.Number != 2 {
		t.Fatalf("got %d after Notify, want 2", b.Number)
	}
}

func TestClientKeyGroupsIPv6ByPrefix(t *testing.T) {
	same := ClientKey("2001:db8:1:2:3:4:5:6")
	if ClientKey("2001:db8:1:2:ffff::1") != same {
		t.Fatal("two addresses in one /64 got different keys")
	}
	if ClientKey("2001:db8:1:3::1") == same {
		t.Fatal("different /64 blocks share a key")
	}
	if got := ClientKey("192.0.2.7"); got != "192.0.2.7" {
		t.Fatalf("IPv4 key %q", got)
	}
	if got := ClientKey("::ffff:192.0.2.7"); got != "192.0.2.7" {
		t.Fatalf("IPv4-mapped key %q", got)
	}
	if got := ClientKey("not-an-ip"); got != "not-an-ip" {
		t.Fatalf("unparsable key %q", got)
	}
}

func TestOptionsAndSwitchFromEnv(t *testing.T) {
	env := map[string]string{"LIVE_MAX_STREAMS": "500", "LIVE_MAX_STREAMS_PER_CLIENT": "x"}
	opts := OptionsFromEnv(func(k string) string { return env[k] })
	if opts.MaxStreams != 500 || opts.MaxStreamsPerKey != 0 {
		t.Fatalf("options %+v", opts)
	}
	if opts.withDefaults().MaxStreamsPerKey != DefaultMaxStreamsPerKey {
		t.Fatal("invalid per-client value did not fall back to the default")
	}
	for v, want := range map[string]bool{"": true, "on": true, "off": false, "OFF": false, "0": false, "false": false} {
		if got := EnabledFromEnv(func(string) string { return v }); got != want {
			t.Fatalf("LIVE_STREAM=%q enabled=%v, want %v", v, got, want)
		}
	}
}
