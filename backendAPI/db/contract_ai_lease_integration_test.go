package db

import (
	"backendAPI/configs"
	"backendAPI/models"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// A lease whose call failed keeps blocking, and the next request has to hear
// that the last attempt failed. A new lease starts clean.
func TestFailedLeaseIsToldApartFromARunningOne(t *testing.T) {
	uri := os.Getenv("CANONICAL_VISIBILITY_MONGO_URI")
	if uri == "" {
		t.Skip("set CANONICAL_VISIBILITY_MONGO_URI to run the explanation-lease test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	database := client.Database("zondscan_explanation_lease_test")
	if err := database.Drop(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = database.Drop(context.Background())
	})
	collection := database.Collection("contractCode")
	previous := configs.ContractInfoCollection
	configs.ContractInfoCollection = collection
	t.Cleanup(func() {
		configs.ContractInfoCollection = previous
	})

	const address, digest = "Qcontract", "source-digest"
	contract := models.ContractInfo{
		Verified:                 true,
		VerificationRecordSchema: models.VerificationRecordSchemaV1,
		VerifiedAt:               "2026-08-27T01:02:03Z",
		SourceCode:               "contract Primary {}",
		ContractName:             "Primary",
		SourceBundleDigest:       digest,
	}
	if _, err := collection.InsertOne(ctx, bson.M{
		"address":                  normalizeAddress(address),
		"verified":                 contract.Verified,
		"verificationRecordSchema": contract.VerificationRecordSchema,
		"verifiedAt":               contract.VerifiedAt,
		"sourceCode":               contract.SourceCode,
		"contractName":             contract.ContractName,
		"sourceBundleDigest":       digest,
	}); err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC()
	acquire := func(at time.Time, token string) (models.AIExplanationLease, error) {
		return acquireAIExplanationLeaseAt(ctx, address, contract, digest, 3*time.Minute, at, token, true)
	}
	blocked := func(at time.Time) *AIExplanationLeaseBusyError {
		t.Helper()
		_, err := acquire(at, "other")
		var busy *AIExplanationLeaseBusyError
		if !errors.As(err, &busy) {
			t.Fatalf("error = %v, want a busy lease", err)
		}
		return busy
	}

	lease, err := acquire(start, "first")
	if err != nil {
		t.Fatal(err)
	}
	if busy := blocked(start.Add(time.Second)); busy.Failed {
		t.Fatal("a running call is reported as failed")
	}
	if err := CooldownAIExplanationLease(ctx, address, lease, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	busy := blocked(start.Add(time.Second))
	if !busy.Failed {
		t.Fatal("a failed call is reported as running")
	}
	if busy.RetryAfterDuration < 178*time.Second || busy.RetryAfterDuration > 3*time.Minute {
		t.Fatalf("blocked for %s, want the rest of the three minutes", busy.RetryAfterDuration)
	}
	if _, err := acquire(start.Add(4*time.Minute), "second"); err != nil {
		t.Fatalf("after the cooldown: %v", err)
	}
	if busy := blocked(start.Add(4*time.Minute + time.Second)); busy.Failed {
		t.Fatal("the new call still carries the old failure")
	}
}
