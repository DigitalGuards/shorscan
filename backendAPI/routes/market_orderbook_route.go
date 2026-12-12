package routes

import (
	"backendAPI/cache"
	"backendAPI/marketdata"
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	marketOrderBookCachePrefix = "market:orderbook:"
	marketOrderBookCacheTTL    = 3 * time.Second
	marketRequestTimeout       = 5 * time.Second
)

type marketOrderBookCacheResult struct {
	snapshot marketdata.OrderBookSnapshot
	fetchErr error
}

// venueRegistry is the shared venue set. Construction failure means a fixed
// compile-time constant is malformed, which no request could recover from,
// so it fails the process at startup rather than degrading every market
// route to a 500 at runtime.
var venueRegistry = mustVenueRegistry()

func mustVenueRegistry() *marketdata.Registry {
	registry, err := marketdata.DefaultRegistry()
	if err != nil {
		panic("build market-data venue registry: " + err.Error())
	}
	return registry
}

// handleMarketOrderBook serves GET /market/orderbook for the fixed QRLUSDT
// spot market across configured liquidity venues. An optional venue query
// parameter selects "all" (the default when multiple venues are configured)
// or one configured venue id; no parameter can choose an upstream URL or symbol.
func handleMarketOrderBook(c *gin.Context) {
	newMarketOrderBookHandler(venueRegistry, routeCache)(c)
}

func newMarketOrderBookHandler(registry *marketdata.Registry, responseCache *cache.TTLCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		allVenues := registry.All()
		multiVenue := len(allVenues) > 1
		requested := strings.TrimSpace(c.Query("venue"))

		var (
			cacheKey   string
			single     marketdata.Venue
			aggregated bool
		)

		switch {
		case requested == "":
			if multiVenue {
				aggregated = true
				cacheKey = marketOrderBookCachePrefix + marketdata.AllVenueID
			} else {
				single = registry.Default()
				cacheKey = marketOrderBookCachePrefix + single.ID()
			}
		case requested == marketdata.AllVenueID:
			if multiVenue {
				aggregated = true
				cacheKey = marketOrderBookCachePrefix + marketdata.AllVenueID
			} else {
				single = registry.Default()
				cacheKey = marketOrderBookCachePrefix + single.ID()
			}
		default:
			resolved, ok := registry.ByID(requested)
			if !ok {
				expected := registry.IDs()
				if multiVenue {
					expected = append([]string{marketdata.AllVenueID}, expected...)
				}
				c.JSON(http.StatusBadRequest, gin.H{
					"error": "unknown venue; expected one of " + strings.Join(expected, ", "),
				})
				return
			}
			single = resolved
			cacheKey = marketOrderBookCachePrefix + single.ID()
		}

		value, err := responseCache.GetOrComputeContext(
			c.Request.Context(),
			cacheKey,
			marketOrderBookCacheTTL,
			func() (interface{}, error) {
				fillCtx, cancel := context.WithTimeout(context.Background(), marketRequestTimeout)
				defer cancel()

				if aggregated {
					snapshot, venueErrs, fetchErr := marketdata.AggregateOrderBooks(fillCtx, allVenues)
					for _, ve := range venueErrs {
						log.Printf("market-data fetch failed for venue %s: %v", ve.VenueID, ve.Err)
					}
					if fetchErr != nil {
						log.Printf("aggregated QRLUSDT market-data fetch failed: %v", fetchErr)
					}
					return marketOrderBookCacheResult{snapshot: snapshot, fetchErr: fetchErr}, nil
				}

				snapshot, fetchErr := single.FetchOrderBook(fillCtx)
				if fetchErr != nil {
					log.Printf("%s QRLUSDT market-data fetch failed: %v", single.Name(), fetchErr)
				} else {
					if snapshot.VenueID == "" {
						snapshot.VenueID = single.ID()
					}
					if len(snapshot.Venues) == 0 {
						snapshot.Venues = []marketdata.OrderBookVenueStatus{
							marketdata.SingleVenueStatus(single, snapshot),
						}
					}
				}
				// Store failures as values for the same short TTL. This prevents a
				// fast upstream 429 or 5xx response from triggering a new request
				// burst for every sequential visitor.
				return marketOrderBookCacheResult{snapshot: snapshot, fetchErr: fetchErr}, nil
			},
		)
		if err != nil {
			if c.Request.Context().Err() != nil {
				return
			}
			log.Printf("market order-book cache failed: %v", err)
			respondInternal(c)
			return
		}
		result, ok := value.(marketOrderBookCacheResult)
		if !ok {
			log.Printf("market order-book cache returned unexpected type %T", value)
			respondInternal(c)
			return
		}
		if result.fetchErr != nil {
			c.Header("Retry-After", "3")
			c.JSON(http.StatusBadGateway, gin.H{"error": "market data temporarily unavailable"})
			return
		}
		c.JSON(http.StatusOK, result.snapshot)
	}
}
