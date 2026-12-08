package configs

import "testing"

func TestDatabaseNameDefaultsToQrldataZ(t *testing.T) {
	t.Setenv("MONGO_DB_NAME", "")
	if got := DatabaseName(); got != DefaultDatabaseName {
		t.Fatalf("DatabaseName() = %q, want %q", got, DefaultDatabaseName)
	}
}

func TestDatabaseNameReadsMongoDBName(t *testing.T) {
	t.Setenv("MONGO_DB_NAME", "  qrldata-net2  ")
	if got := DatabaseName(); got != "qrldata-net2" {
		t.Fatalf("DatabaseName() = %q, want qrldata-net2", got)
	}
}
