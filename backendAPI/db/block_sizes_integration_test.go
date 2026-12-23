package db

import (
	"backendAPI/configs"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// The cap must drop the oldest rows: with more rows than the cap, the series
// ends at the newest block and is sorted oldest first.
func TestReturnBlockSizesGivesTheNewestRows(t *testing.T) {
	uri := os.Getenv("CANONICAL_VISIBILITY_MONGO_URI")
	if uri == "" {
		t.Skip("set CANONICAL_VISIBILITY_MONGO_URI to run the block-size test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	database := client.Database("zondscan_block_sizes_test")
	if err := database.Drop(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = database.Drop(context.Background())
	})
	const total = blockSizePoints + 500
	rows := make([]interface{}, 0, total)
	for i := total - 1; i >= 0; i-- { // stored newest first, as the syncer does
		rows = append(rows, bson.M{
			"blockNumber": fmt.Sprintf("0x%x", i),
			"timestamp":   fmt.Sprintf("0x%x", 0x6b000000+i*60),
			"size":        "0x384",
		})
	}
	collection := database.Collection("averageBlockSize")
	if _, err := collection.InsertMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	previous := configs.BlockSizesCollection
	configs.BlockSizesCollection = collection
	t.Cleanup(func() {
		configs.BlockSizesCollection = previous
	})

	got, err := ReturnBlockSizes()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != blockSizePoints {
		t.Fatalf("rows = %d, want %d", len(got), blockSizePoints)
	}
	for i, row := range got {
		if want := fmt.Sprintf("0x%x", total-blockSizePoints+i); row["blockNumber"] != want {
			t.Fatalf("row %d is block %v, want %s", i, row["blockNumber"], want)
		}
	}
}
