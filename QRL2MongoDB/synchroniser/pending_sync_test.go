package synchroniser

import (
	"QRL2MongoDB/db"
	"QRL2MongoDB/models"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func pendingVerificationTestReceipt(hash, blockNumber, blockHash string) *models.TransactionReceipt {
	receipt := &models.TransactionReceipt{}
	receipt.Result.TransactionHash = hash
	receipt.Result.BlockNumber = blockNumber
	receipt.Result.BlockHash = blockHash
	receipt.Result.Status = "0x1"
	return receipt
}

func immediatePendingMutationLock(fn func() error) error {
	return fn()
}

func TestCompletedCanonicalReceiptFilterFencesExactBlockAndTransaction(t *testing.T) {
	hash := "0xtx"
	receipt := pendingVerificationTestReceipt(hash, "0x2a", "0xblock")

	filter, err := completedCanonicalReceiptFilter(hash, receipt)
	if err != nil {
		t.Fatal(err)
	}
	want := bson.M{
		"ingestionState":           db.BlockIngestionComplete,
		"result.number":            "0x2a",
		"result.hash":              "0xblock",
		"result.transactions.hash": hash,
	}
	if !reflect.DeepEqual(filter, want) {
		t.Fatalf("canonical receipt filter = %#v, want %#v", filter, want)
	}
}

func TestCompletedCanonicalReceiptFilterRejectsIncompleteOrMismatchedIdentity(t *testing.T) {
	hash := "0xtx"
	tests := []struct {
		name    string
		receipt *models.TransactionReceipt
	}{
		{name: "nil receipt"},
		{name: "missing block number", receipt: pendingVerificationTestReceipt(hash, "", "0xblock")},
		{name: "missing block hash", receipt: pendingVerificationTestReceipt(hash, "0x2a", "")},
		{name: "different transaction", receipt: pendingVerificationTestReceipt("0xother", "0x2a", "0xblock")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := completedCanonicalReceiptFilter(hash, test.receipt); err == nil {
				t.Fatal("expected receipt identity validation failure")
			}
		})
	}
}

func TestPendingReceiptRequiresExactlyOneCompleteCanonicalBlock(t *testing.T) {
	hash := "0xtx"
	receipt := pendingVerificationTestReceipt(hash, "0x2a", "0xblock")
	tests := []struct {
		name          string
		canonical     int64
		wantMarked    bool
		wantMarkCalls int
		wantErr       bool
	}{
		{name: "orphaned receipt", canonical: 0},
		{name: "one canonical block", canonical: 1, wantMarked: true, wantMarkCalls: 1},
		{name: "duplicate canonical blocks", canonical: 2, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			markCalls := 0
			_, marked, err := verifyPendingTransactionWithOperations(
				hash,
				func(string) (*models.TransactionReceipt, error) { return receipt, nil },
				pendingVerificationOperations{
					withMutationLock: immediatePendingMutationLock,
					countCanonicalBlocks: func(bson.M) (int64, error) {
						return test.canonical, nil
					},
					markMined: func(string) (bool, error) {
						markCalls++
						return true, nil
					},
				},
			)
			if marked != test.wantMarked {
				t.Fatalf("marked mined = %v, want %v", marked, test.wantMarked)
			}
			if markCalls != test.wantMarkCalls {
				t.Fatalf("mark calls = %d, want %d", markCalls, test.wantMarkCalls)
			}
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestPendingReceiptFetchedBeforeRollbackCannotTombstoneReinsertedTransaction(t *testing.T) {
	hash := "0xtx"
	receipt := pendingVerificationTestReceipt(hash, "0x2a", "0xorphaned")
	var mutationMu sync.Mutex
	mutationMu.Lock()
	receiptFetched := make(chan struct{})
	waitingForMutationLock := make(chan struct{})
	type verificationResult struct {
		marked bool
		err    error
	}
	done := make(chan verificationResult, 1)

	canonicalCount := int64(1)
	rollbackFinished := false
	markCalls := 0
	go func() {
		_, marked, err := verifyPendingTransactionWithOperations(
			hash,
			func(string) (*models.TransactionReceipt, error) {
				close(receiptFetched)
				return receipt, nil
			},
			pendingVerificationOperations{
				withMutationLock: func(fn func() error) error {
					close(waitingForMutationLock)
					mutationMu.Lock()
					defer mutationMu.Unlock()
					return fn()
				},
				countCanonicalBlocks: func(bson.M) (int64, error) {
					if !rollbackFinished {
						return 0, errors.New("canonical check ran before rollback completed")
					}
					return canonicalCount, nil
				},
				markMined: func(string) (bool, error) {
					markCalls++
					return true, nil
				},
			},
		)
		done <- verificationResult{marked: marked, err: err}
	}()

	<-receiptFetched
	<-waitingForMutationLock
	// Simulate rollback deleting the old complete block and making the tx
	// eligible for a fresh pending insert while the verifier waits at the same
	// canonical mutation boundary.
	canonicalCount = 0
	rollbackFinished = true
	mutationMu.Unlock()

	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.marked {
			t.Fatal("orphaned receipt marked the reinserted pending transaction mined")
		}
		if markCalls != 0 {
			t.Fatalf("mark calls = %d, want 0", markCalls)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending receipt verification did not finish")
	}
}

func TestUnseenPendingCutoffNeedsACompletePoll(t *testing.T) {
	if _, ok := unseenPendingCutoff(0, UNSEEN_PENDING_GRACE); ok {
		t.Fatal("cutoff reported before any complete mempool poll")
	}
	poll := time.Date(2026, 12, 21, 2, 10, 0, 0, time.UTC)
	cutoff, ok := unseenPendingCutoff(poll.UnixNano(), 5*time.Minute)
	if !ok {
		t.Fatal("cutoff missing after a complete mempool poll")
	}
	if want := poll.Add(-5 * time.Minute); !cutoff.Equal(want) {
		t.Fatalf("cutoff = %v, want %v", cutoff, want)
	}
}

func TestDropUnseenPendingTransaction(t *testing.T) {
	cutoff := time.Date(2026, 12, 21, 2, 5, 0, 0, time.UTC)
	nullReceipt := &models.TransactionReceipt{}
	tests := []struct {
		name        string
		receipt     *models.TransactionReceipt
		ok          bool
		deleted     bool
		deleteErr   error
		wantDropped bool
		wantCalls   int
		wantErr     bool
	}{
		{name: "unseen without receipt is removed", receipt: nullReceipt, ok: true, deleted: true, wantDropped: true, wantCalls: 1},
		{name: "nil receipt is removed", ok: true, deleted: true, wantDropped: true, wantCalls: 1},
		{name: "row refreshed by a newer poll is kept", receipt: nullReceipt, ok: true, deleted: false, wantCalls: 1},
		{name: "no complete poll keeps the row", receipt: nullReceipt, ok: false},
		{name: "receipt keeps the row", receipt: pendingVerificationTestReceipt("0xtx", "0x2a", "0xblock"), ok: true},
		{name: "block reference without status keeps the row", receipt: pendingVerificationTestReceipt("0xtx", "0x2a", ""), ok: true},
		{name: "delete error is returned", receipt: nullReceipt, ok: true, deleteErr: errors.New("mongo down"), wantCalls: 1, wantErr: true},
	}
	// The block-reference case must not carry a status.
	tests[5].receipt.Result.Status = ""
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			dropped, err := dropUnseenPendingTransaction("0xtx", test.receipt, cutoff, test.ok,
				func(hash string, gotCutoff time.Time) (bool, error) {
					calls++
					if hash != "0xtx" || !gotCutoff.Equal(cutoff) {
						t.Fatalf("delete called with %s %v", hash, gotCutoff)
					}
					return test.deleted, test.deleteErr
				})
			if dropped != test.wantDropped {
				t.Fatalf("dropped = %v, want %v", dropped, test.wantDropped)
			}
			if calls != test.wantCalls {
				t.Fatalf("delete calls = %d, want %d", calls, test.wantCalls)
			}
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestCompleteTxPoolSnapshot(t *testing.T) {
	empty := &models.TxPoolContentResponse{}
	if isCompleteTxPoolSnapshot(empty, 0) {
		t.Fatal("a null result counted as a complete snapshot")
	}
	emptyPool := &models.TxPoolContentResponse{}
	emptyPool.Result.Pending = map[string]map[string]models.PendingTransaction{}
	emptyPool.Result.Queued = map[string]map[string]models.PendingTransaction{}
	if !isCompleteTxPoolSnapshot(emptyPool, 0) {
		t.Fatal("an empty pool did not count as a complete snapshot")
	}
	if isCompleteTxPoolSnapshot(emptyPool, 1) {
		t.Fatal("a snapshot with a failed write counted as complete")
	}
	if isCompleteTxPoolSnapshot(nil, 0) {
		t.Fatal("a missing response counted as a complete snapshot")
	}
}

func TestProcessTxPoolGroupCountsFailures(t *testing.T) {
	group := map[string]map[string]models.PendingTransaction{
		"Qsender": {
			"0x1": {Hash: "0xok"},
			"0x2": {Hash: "0xfail"},
		},
	}
	now := time.Now()
	var written []models.PendingTransaction
	count, failed := processTxPoolGroup(group, now, func(tx *models.PendingTransaction) error {
		if tx.Hash == "0xfail" {
			return errors.New("write failed")
		}
		written = append(written, *tx)
		return nil
	})
	if count != 1 || failed != 1 {
		t.Fatalf("count, failed = %d, %d, want 1, 1", count, failed)
	}
	if len(written) != 1 || written[0].From != "Qsender" || written[0].Nonce != "0x1" || written[0].Status != "pending" {
		t.Fatalf("written row = %#v", written)
	}
}
