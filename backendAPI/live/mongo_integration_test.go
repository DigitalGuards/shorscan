package live

import (
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestMongoSourceAgainstMongo(t *testing.T) {
	uri := os.Getenv("LIVE_MONGO_URI")
	if uri == "" {
		t.Skip("set LIVE_MONGO_URI (a replica set member) to run the Mongo source test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	database := client.Database("live_source_test")
	if err := database.Drop(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Drop(context.Background()) })
	blocks := database.Collection("blocks")
	syncState := database.Collection("sync_state")

	tx := func(h string) bson.M { return bson.M{"hash": h, "from": "Qsender", "input": "0x"} }
	if _, err := blocks.InsertMany(ctx, []interface{}{
		bson.M{"blockNumberInt": int64(1), "ingestionState": "complete", "result": bson.M{"hash": "0xb1", "number": "0x1", "timestamp": "0x10", "transactions": bson.A{}}},
		bson.M{"blockNumberInt": int64(2), "ingestionState": "complete", "result": bson.M{"hash": "0xb2", "number": "0x2", "timestamp": "0x6b194644", "transactions": bson.A{tx("0xt1"), tx("0xt2"), tx("0xt3")}}},
		bson.M{"blockNumberInt": int64(3), "ingestionState": "pending", "result": bson.M{"hash": "0xb3", "number": "0x3", "timestamp": "0x30"}},
		bson.M{"blockNumberInt": int64(4), "ingestionState": "complete", "result": bson.M{"hash": "0xb4", "number": "0x4", "timestamp": "0x40"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := syncState.InsertOne(ctx, bson.M{"_id": SyncCursorID, "block_number": "0x2", "block_number_int": int64(2)}); err != nil {
		t.Fatal(err)
	}

	src := NewMongoSource(blocks, syncState, "complete")
	if c, err := src.Cursor(ctx); err != nil || c != 2 {
		t.Fatalf("cursor %d, %v; want 2", c, err)
	}
	heads, err := src.Heads(ctx, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(heads) != 2 || heads[0] != (Head{1, "0xb1"}) || heads[1] != (Head{2, "0xb2"}) {
		t.Fatalf("heads %v, want the two completed blocks", heads)
	}
	got, err := src.Blocks(ctx, []int64{2, 1, 3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("blocks %+v, want 1 and 2 (3 is pending)", got)
	}
	b1, b2 := got[0], got[1]
	if b1.Number != 1 || b1.TxCount != 0 || b1.TxHashes == nil || len(b1.TxHashes) != 0 || b1.TxHashesTruncated || b1.Timestamp != 16 {
		t.Fatalf("block 1 = %+v", b1)
	}
	if b2.Number != 2 || b2.Hash != "0xb2" || b2.TxCount != 3 || len(b2.TxHashes) != 2 || b2.TxHashes[0] != "0xt1" || !b2.TxHashesTruncated || b2.Timestamp != 0x6b194644 {
		t.Fatalf("block 2 = %+v", b2)
	}
	if got, err := src.Blocks(ctx, []int64{4}, 500); err != nil || len(got) != 1 || got[0].TxCount != 0 || got[0].TxHashes == nil {
		t.Fatalf("block without a transactions field = %+v, %v", got, err)
	}

	// Rows from older syncers carry only the hex string.
	if _, err := syncState.UpdateOne(ctx, bson.M{"_id": SyncCursorID}, bson.M{"$unset": bson.M{"block_number_int": ""}, "$set": bson.M{"block_number": "0x1f"}}); err != nil {
		t.Fatal(err)
	}
	if c, err := src.Cursor(ctx); err != nil || c != 31 {
		t.Fatalf("hex-only cursor %d, %v; want 31", c, err)
	}

	notified := make(chan struct{}, 16)
	watchCtx, stopWatch := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		src.Watch(watchCtx, func() { notified <- struct{}{} })
	}()
	select {
	case <-notified:
	case <-time.After(10 * time.Second):
		t.Fatal("no notify when the change stream opened")
	}
	if mode := src.Mode(); mode != modeChangeStream {
		t.Fatalf("watch mode %q, want %q", mode, modeChangeStream)
	}
	// Another sync_state row must not wake the hub; the cursor row must.
	if _, err := syncState.InsertOne(ctx, bson.M{"_id": "validator_history", "epoch": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := syncState.UpdateOne(ctx, bson.M{"_id": SyncCursorID}, bson.M{"$set": bson.M{"block_number": "0x4", "block_number_int": int64(4)}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-notified:
	case <-time.After(10 * time.Second):
		t.Fatal("no notify after the cursor moved")
	}
	select {
	case <-notified:
		t.Fatal("notified for a sync_state row other than the cursor")
	case <-time.After(1500 * time.Millisecond):
	}
	stopWatch()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not return after its context ended")
	}
}
