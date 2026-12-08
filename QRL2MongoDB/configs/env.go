package configs

import (
	"log"
	"os"
	"strings"
	"sync"

	"github.com/joho/godotenv"
)

var loadEnvOnce sync.Once

// LoadEnv loads .env into the process environment (idempotent). Entrypoints
// must call it before reading any config from os.Getenv: since ConnectDB
// stopped running at package init, nothing loads .env implicitly anymore.
// Missing .env is fine: real environment variables take precedence anyway.
func LoadEnv() {
	loadEnvOnce.Do(func() {
		if err := godotenv.Load(); err != nil {
			log.Println("Warning: .env file not found, using environment variables")
		}
	})
}

func EnvMongoURI() string {
	// If MONGOURI is already set (e.g., via Docker), use it directly
	if uri := os.Getenv("MONGOURI"); uri != "" {
		return uri
	}

	// Otherwise, try to load from .env file
	LoadEnv()

	return os.Getenv("MONGOURI")
}

// DefaultDatabaseName is the Mongo database used when MONGO_DB_NAME is unset.
const DefaultDatabaseName = "qrldata-z"

// DatabaseName returns the Mongo database of this deployment: MONGO_DB_NAME
// when set, else qrldata-z. A new network gets its own database this way
// while MONGOURI stays as it is. The API, the explorer site's faucet store
// and the maintenance scripts read the same key, so set it for all of them.
func DatabaseName() string {
	if name := strings.TrimSpace(os.Getenv("MONGO_DB_NAME")); name != "" {
		return name
	}
	return DefaultDatabaseName
}
