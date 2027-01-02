package db

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"backendAPI/configs"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Rows of one block share their time and their height, and holders can share a
// balance. Each row must still be on exactly one page, whatever a page holds.
func TestPagedListsDeliverEveryRowOnceAgainstMongo(t *testing.T) {
	uri := os.Getenv("CANONICAL_VISIBILITY_MONGO_URI")
	if uri == "" {
		t.Skip("set CANONICAL_VISIBILITY_MONGO_URI to run the Mongo page-order test")
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "mongodb" || !net.ParseIP(parsed.Hostname()).IsLoopback() {
		t.Fatal("page-order fixtures require an explicit loopback MongoDB address")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	database := client.Database("zondscan_page_order_" + primitive.NewObjectID().Hex())
	collections := map[string]**mongo.Collection{
		"blocks":                       &configs.BlocksCollection,
		"transactionByAddress":         &configs.TransactionByAddressCollection,
		"internalTransactionByAddress": &configs.InternalTransactionByAddressCollection,
		"tokenTransfers":               &configs.TokenTransfersCollection,
		"tokenBalances":                &configs.TokenBalancesCollection,
		"pending_transactions":         &configs.PendingTransactionsCollection,
	}
	for name, collection := range collections {
		previous := *collection
		*collection = database.Collection(name)
		t.Cleanup(func() { *collection = previous })
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if err := database.Drop(cleanupCtx); err != nil {
			t.Errorf("drop isolated fixture database: %v", err)
		}
		_ = client.Disconnect(cleanupCtx)
	})
	insert := func(collection *mongo.Collection, rows []interface{}) {
		t.Helper()
		if _, err := collection.InsertMany(ctx, rows); err != nil {
			t.Fatalf("insert %s fixtures: %v", collection.Name(), err)
		}
	}

	const older, tied = 12, 90
	holder, contract := "Q"+strings.Repeat("1", 128), "Q"+strings.Repeat("2", 128)
	blockHash := func(height int) string { return fmt.Sprintf("0x%0128x", height) }
	var blocks, transactions, internals, transfers, balances, pending []interface{}
	for height := 1; height <= older+1; height++ {
		blocks = append(blocks, bson.M{
			"result":         bson.M{"number": fmt.Sprintf("0x%x", height), "hash": blockHash(height)},
			"ingestionState": "complete", "tokenIngestionState": "complete",
		})
	}
	firstSeen := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= older+tied; i++ {
		// One payment in each older block, all others in the newest one.
		height := min(i, older+1)
		number, seconds := fmt.Sprintf("0x%x", height), fmt.Sprintf("0x%08x", 1000+height)
		hash := fmt.Sprintf("0x%0128x", 1000+i)
		from, to := holder, fmt.Sprintf("Q%0128x", i)
		if i%2 == 0 {
			from, to = to, from
		}
		transactions = append(transactions, bson.M{
			"txHash": hash, "from": from, "to": to, "amount": 1, "timeStamp": seconds, "blockNumber": number,
		})
		internals = append(internals, bson.M{
			"hash": hash, "from": from, "to": to, "blockTimestamp": seconds, "blockNumber": number,
		})
		transfers = append(transfers, bson.M{
			"txHash": hash, "from": from, "to": to, "contractAddress": contract,
			"blockNumber": number, "blockNumberInt": int64(height), "blockHash": blockHash(height),
		})
		balances = append(balances, bson.M{
			"contractAddress": contract, "holderAddress": fmt.Sprintf("Q%0128x", i), "tokenID": "7",
			"balance": fmt.Sprint(height), "blockNumber": number,
		})
		pending = append(pending, bson.M{
			"_id": hash, "status": "pending", "createdAt": firstSeen.Add(time.Duration(height) * time.Minute),
		})
	}
	insert(configs.BlocksCollection, blocks)
	insert(configs.TransactionByAddressCollection, transactions)
	insert(configs.InternalTransactionByAddressCollection, internals)
	insert(configs.TokenTransfersCollection, transfers)
	insert(configs.TokenBalancesCollection, balances)
	insert(configs.PendingTransactionsCollection, pending)
	// The network's list takes its order from this index, as on the server.
	if _, err := configs.TransactionByAddressCollection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "timeStamp", Value: -1}},
	}); err != nil {
		t.Fatal(err)
	}

	// Every list gives the rows of one page: what names a row, and its rank.
	type row struct{ name, rank string }
	lists := map[string]func(page, limit int) ([]row, error){
		"transactions of the network": func(page, limit int) (rows []row, err error) {
			found, err := ReturnTransactionsNetwork(page, limit)
			for _, tx := range found {
				rows = append(rows, row{tx.TxHash, tx.TimeStamp})
			}
			return rows, err
		},
		"transactions of an address": func(page, limit int) (rows []row, err error) {
			found, err := ReturnAllTransactionsByAddress(holder, page, limit)
			for _, tx := range found {
				rows = append(rows, row{tx.TxHash, tx.TimeStamp})
			}
			return rows, err
		},
		"payments of an address": func(page, limit int) (rows []row, err error) {
			found, err := ReturnNonZeroTransactions(holder, page, limit)
			for _, tx := range found {
				rows = append(rows, row{tx.TxHash, tx.TimeStamp})
			}
			return rows, err
		},
		"internal transactions of an address": func(page, limit int) (rows []row, err error) {
			found, err := ReturnAllInternalTransactionsByAddress(holder, page, limit)
			for _, tx := range found {
				rows = append(rows, row{tx.Hash, fmt.Sprint(tx.BlockTimestamp)})
			}
			return rows, err
		},
		"transfers of a token": func(page, limit int) (rows []row, err error) {
			found, _, err := GetTokenTransfers(contract, page-1, limit)
			for _, transfer := range found {
				rows = append(rows, row{transfer.TxHash, fmt.Sprintf("%8s", transfer.BlockNumber)})
			}
			return rows, err
		},
		"token transfers of an address": func(page, limit int) (rows []row, err error) {
			found, _, err := GetTokenTransfersByAddress(holder, page-1, limit)
			for _, transfer := range found {
				rows = append(rows, row{transfer.TxHash, fmt.Sprintf("%8s", transfer.BlockNumber)})
			}
			return rows, err
		},
		"holders of a token": func(page, limit int) (rows []row, err error) {
			found, _, err := GetTokenHolders(contract, "", page-1, limit)
			for _, balance := range found {
				rows = append(rows, row{balance.HolderAddress, fmt.Sprintf("%8s", balance.Balance)})
			}
			return rows, err
		},
		"holders of one token ID": func(page, limit int) (rows []row, err error) {
			found, _, err := GetTokenHolders(contract, "7", page-1, limit)
			for _, balance := range found {
				rows = append(rows, row{balance.HolderAddress, fmt.Sprintf("%8s", balance.Balance)})
			}
			return rows, err
		},
		"pending transactions": func(page, limit int) (rows []row, err error) {
			found, err := GetPendingTransactions(page, limit)
			if err != nil {
				return nil, err
			}
			for _, tx := range found.Transactions {
				rows = append(rows, row{tx.Hash, tx.CreatedAt.Format(time.RFC3339)})
			}
			return rows, nil
		},
	}
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			for _, limit := range []int{7, 10, 20, 25, 50} {
				seen := map[string]int{}
				last := ""
				for page := 1; page <= (older+tied)/limit+1; page++ {
					rows, err := list(page, limit)
					if err != nil {
						t.Fatal(err)
					}
					for _, row := range rows {
						if last != "" && row.rank > last {
							t.Fatalf("pages of %d: %s stands after %s", limit, row.rank, last)
						}
						last = row.rank
						seen[row.name]++
					}
				}
				repeated := 0
				for _, times := range seen {
					repeated += times - 1
				}
				if len(seen) != older+tied || repeated != 0 {
					t.Errorf("pages of %d: %d of %d rows delivered, %d repeated", limit, len(seen), older+tied, repeated)
				}
			}
		})
	}
}
