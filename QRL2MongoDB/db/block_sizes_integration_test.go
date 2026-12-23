//go:build integration

// Integration coverage for the block-size rows behind /blocksizes. Needs a
// live, throwaway MongoDB:
//
//	MONGOURI=mongodb://127.0.0.1:28017 go test -tags integration -run BlockSize ./db/
package db

import (
	"context"
	"fmt"
	"testing"

	"QRL2MongoDB/configs"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// TestBlockSizeRowsMatchCompleteBlocks checks that every complete block gives
// one row with its size and transaction count, and that a block which is still
// being ingested gives none.
func TestBlockSizeRowsMatchCompleteBlocks(t *testing.T) {
	ctx := context.Background()
	clean := func() {
		if _, err := configs.BlocksCollections.DeleteMany(ctx, bson.M{}); err != nil {
			t.Fatalf("cleanup blocks: %v", err)
		}
		if _, err := configs.AverageBlockSizeCollections.DeleteMany(ctx, bson.M{}); err != nil {
			t.Fatalf("cleanup block sizes: %v", err)
		}
	}
	if n, err := configs.BlocksCollections.CountDocuments(ctx, bson.M{}); err != nil || n != 0 {
		t.Skipf("needs an empty blocks collection (documents: %d, error: %v)", n, err)
	}
	defer clean()

	var docs []interface{}
	for i := 0; i < 5; i++ {
		txs := []interface{}{}
		for j := 0; j < i; j++ {
			txs = append(txs, bson.M{"hash": fmt.Sprintf("0x%d%d", i, j)})
		}
		state := BlockIngestionComplete
		if i == 4 {
			state = "pending"
		}
		docs = append(docs, bson.M{
			"blockNumberInt": int64(i),
			"ingestionState": state,
			"result": bson.M{
				"number":       fmt.Sprintf("0x%x", i),
				"timestamp":    fmt.Sprintf("0x6930%04x", i),
				"size":         fmt.Sprintf("0x%x", 900+i),
				"transactions": txs,
			},
		})
	}
	if _, err := configs.BlocksCollections.InsertMany(ctx, docs); err != nil {
		t.Fatalf("seed blocks: %v", err)
	}

	// Twice: the second run replaces the rows of the first.
	for run := 0; run < 2; run++ {
		if err := UpdateBlockSizeCollection(); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
	}

	cur, err := configs.AverageBlockSizeCollections.Find(ctx, bson.M{}, options.Find().SetSort(bson.M{"timestamp": 1}))
	if err != nil {
		t.Fatalf("read rows: %v", err)
	}
	var rows []struct {
		BlockNumber      string `bson:"blockNumber"`
		Size             string `bson:"size"`
		TransactionCount int    `bson:"transactionCount"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		t.Fatalf("decode rows: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	for i, r := range rows {
		if r.BlockNumber != fmt.Sprintf("0x%x", i) || r.Size != fmt.Sprintf("0x%x", 900+i) || r.TransactionCount != i {
			t.Fatalf("row %d = %+v", i, r)
		}
	}
}
