package live

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// SyncCursorID is the sync_state document the syncer moves after a block's
// companion rows are complete.
const SyncCursorID = "last_synced_block"

const (
	modeStarting     = "starting"
	modeChangeStream = "change stream"
	modePoll         = "poll"

	defaultPollInterval = time.Second
	maxWatchBackoff     = time.Minute
)

// MongoSource reads blocks and the sync cursor from the explorer database and
// watches the cursor with a change stream, polling while the stream is down.
type MongoSource struct {
	blocks         *mongo.Collection
	syncState      *mongo.Collection
	completedState string
	pollInterval   time.Duration
	mode           atomic.Value // string
}

// NewMongoSource reads blocks whose ingestionState equals completedState.
func NewMongoSource(blocks, syncState *mongo.Collection, completedState string) *MongoSource {
	m := &MongoSource{
		blocks:         blocks,
		syncState:      syncState,
		completedState: completedState,
		pollInterval:   defaultPollInterval,
	}
	m.mode.Store(modeStarting)
	return m
}

// Cursor implements Source.
func (m *MongoSource) Cursor(ctx context.Context) (int64, error) {
	var doc struct {
		BlockNumber    string `bson:"block_number"`
		BlockNumberInt *int64 `bson:"block_number_int"`
	}
	if err := m.syncState.FindOne(ctx, bson.D{{Key: "_id", Value: SyncCursorID}}).Decode(&doc); err != nil {
		return 0, err
	}
	if doc.BlockNumberInt != nil {
		return *doc.BlockNumberInt, nil
	}
	// Rows from older syncers carry only the hex string.
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(doc.BlockNumber), "0x"), 16, 64)
	if err != nil {
		return 0, fmt.Errorf("sync cursor %q: %w", doc.BlockNumber, err)
	}
	return n, nil
}

// Heads implements Source.
func (m *MongoSource) Heads(ctx context.Context, from, to int64) ([]Head, error) {
	filter := bson.D{
		{Key: "ingestionState", Value: m.completedState},
		{Key: "blockNumberInt", Value: bson.D{{Key: "$gte", Value: from}, {Key: "$lte", Value: to}}},
	}
	opts := options.Find().
		SetProjection(bson.D{{Key: "_id", Value: 0}, {Key: "blockNumberInt", Value: 1}, {Key: "result.hash", Value: 1}}).
		SetSort(bson.D{{Key: "blockNumberInt", Value: 1}})
	cur, err := m.blocks.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number int64 `bson:"blockNumberInt"`
		Result struct {
			Hash string `bson:"hash"`
		} `bson:"result"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	heads := make([]Head, 0, len(rows))
	for _, row := range rows {
		heads = append(heads, Head{Number: row.Number, Hash: row.Result.Hash})
	}
	return heads, nil
}

// Blocks implements Source. The hash list is cut in the database, so a very
// full block never travels whole.
func (m *MongoSource) Blocks(ctx context.Context, numbers []int64, maxTxHashes int) ([]Block, error) {
	if len(numbers) == 0 {
		return nil, nil
	}
	txs := bson.D{{Key: "$ifNull", Value: bson.A{"$result.transactions", bson.A{}}}}
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.D{
			{Key: "ingestionState", Value: m.completedState},
			{Key: "blockNumberInt", Value: bson.D{{Key: "$in", Value: numbers}}},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "blockNumberInt", Value: 1}}}},
		{{Key: "$project", Value: bson.D{
			{Key: "_id", Value: 0},
			{Key: "number", Value: "$blockNumberInt"},
			{Key: "hash", Value: "$result.hash"},
			{Key: "timestamp", Value: "$result.timestamp"},
			{Key: "txCount", Value: bson.D{{Key: "$size", Value: txs}}},
			{Key: "txHashes", Value: bson.D{{Key: "$slice", Value: bson.A{
				bson.D{{Key: "$map", Value: bson.D{
					{Key: "input", Value: txs},
					{Key: "as", Value: "tx"},
					{Key: "in", Value: "$$tx.hash"},
				}}},
				maxTxHashes,
			}}}},
		}}},
	}
	cur, err := m.blocks.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Number    int64    `bson:"number"`
		Hash      string   `bson:"hash"`
		Timestamp string   `bson:"timestamp"`
		TxCount   int      `bson:"txCount"`
		TxHashes  []string `bson:"txHashes"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	blocks := make([]Block, 0, len(rows))
	for _, row := range rows {
		ts, _ := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(row.Timestamp), "0x"), 16, 64)
		hashes := row.TxHashes
		if hashes == nil {
			hashes = []string{}
		}
		blocks = append(blocks, Block{
			Number:            row.Number,
			Hash:              row.Hash,
			Timestamp:         ts,
			TxCount:           row.TxCount,
			TxHashes:          hashes,
			TxHashesTruncated: row.TxCount > len(hashes),
		})
	}
	return blocks, nil
}

// Mode implements Watcher.
func (m *MongoSource) Mode() string {
	return m.mode.Load().(string)
}

func (m *MongoSource) setMode(mode string) {
	if previous := m.mode.Swap(mode); previous != mode {
		log.Printf("live: watching the sync cursor by %s", mode)
	}
}

// Watch implements Watcher. Each (re)opened change stream starts with one
// notify, so anything that changed while it was closed is picked up.
func (m *MongoSource) Watch(ctx context.Context, notify func()) {
	pipeline := mongo.Pipeline{{{Key: "$match", Value: bson.D{
		{Key: "documentKey._id", Value: SyncCursorID},
		{Key: "operationType", Value: bson.D{{Key: "$in", Value: bson.A{"insert", "update", "replace"}}}},
	}}}}
	backoff := time.Second
	for ctx.Err() == nil {
		stream, err := m.syncState.Watch(ctx, pipeline)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("live: change stream unavailable (%v); polling for %s", err, backoff)
			m.setMode(modePoll)
			m.poll(ctx, backoff, notify)
			backoff = nextBackoff(backoff)
			continue
		}
		m.setMode(modeChangeStream)
		backoff = time.Second
		notify()
		for stream.Next(ctx) {
			notify()
		}
		err = stream.Err()
		_ = stream.Close(context.Background())
		if ctx.Err() != nil {
			return
		}
		log.Printf("live: change stream ended (%v); polling for %s", err, backoff)
		m.setMode(modePoll)
		m.poll(ctx, backoff, notify)
		backoff = nextBackoff(backoff)
	}
}

func (m *MongoSource) poll(ctx context.Context, d time.Duration, notify func()) {
	deadline := time.NewTimer(d)
	defer deadline.Stop()
	tick := time.NewTicker(m.pollInterval)
	defer tick.Stop()
	notify()
	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
			notify()
		}
	}
}

func nextBackoff(d time.Duration) time.Duration {
	if d *= 2; d > maxWatchBackoff {
		return maxWatchBackoff
	}
	return d
}
