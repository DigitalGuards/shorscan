package routes

import (
	"backendAPI/cache"
	"backendAPI/db"
	"backendAPI/marketdata"
	"backendAPI/models"
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	marketFundFlowCacheTTL = 30 * time.Second
	// dailyBarDays preserves the daily chart span for intraday windows.
	dailyBarDays = 5
)

// fundFlowWindow is one selectable rollup window. Step sets the resolution
// of the net-inflow series, chosen so every window returns 12-30 points:
// enough shape to read, few enough to stay legible on a narrow card.
type fundFlowWindow struct {
	ID        string
	Duration  time.Duration
	Step      time.Duration
	DailyDays int
}

// fundFlowWindows is ordered shortest first, which is the order the UI
// renders its selector.
var fundFlowWindows = []fundFlowWindow{
	{ID: "15m", Duration: 15 * time.Minute, Step: time.Minute, DailyDays: dailyBarDays},
	{ID: "30m", Duration: 30 * time.Minute, Step: 2 * time.Minute, DailyDays: dailyBarDays},
	{ID: "1h", Duration: time.Hour, Step: 5 * time.Minute, DailyDays: dailyBarDays},
	{ID: "2h", Duration: 2 * time.Hour, Step: 10 * time.Minute, DailyDays: dailyBarDays},
	{ID: "4h", Duration: 4 * time.Hour, Step: 15 * time.Minute, DailyDays: dailyBarDays},
	{ID: "1d", Duration: 24 * time.Hour, Step: time.Hour, DailyDays: dailyBarDays},
	{ID: "7d", Duration: 7 * 24 * time.Hour, Step: 6 * time.Hour, DailyDays: 7},
	{ID: "30d", Duration: 30 * 24 * time.Hour, Step: 24 * time.Hour, DailyDays: 30},
}

const defaultFundFlowWindow = "1d"

func lookupFundFlowWindow(id string) (fundFlowWindow, bool) {
	for _, window := range fundFlowWindows {
		if window.ID == id {
			return window, true
		}
	}
	return fundFlowWindow{}, false
}

func fundFlowWindowIDs() []string {
	ids := make([]string, 0, len(fundFlowWindows))
	for _, window := range fundFlowWindows {
		ids = append(ids, window.ID)
	}
	return ids
}

// fundFlowStore is the read seam over stored trades, so the handler can be
// exercised without Mongo.
type fundFlowStore interface {
	Buckets(ctx context.Context, venues []string, from, to time.Time) ([]models.MarketFlowBucket, error)
	Series(ctx context.Context, venues []string, from, to time.Time, step time.Duration) ([]models.MarketFlowPoint, error)
	Daily(ctx context.Context, venues []string, from, to time.Time) ([]models.MarketFlowPoint, error)
	Coverage(ctx context.Context, venues []string, windowStart time.Time) (models.MarketFlowCoverage, error)
}

type mongoFundFlowStore struct{}

func (mongoFundFlowStore) Buckets(ctx context.Context, venues []string, from, to time.Time) ([]models.MarketFlowBucket, error) {
	return db.MarketFlowBuckets(ctx, venues, from, to)
}

func (mongoFundFlowStore) Series(ctx context.Context, venues []string, from, to time.Time, step time.Duration) ([]models.MarketFlowPoint, error) {
	return db.MarketFlowSeries(ctx, venues, from, to, step)
}

func (mongoFundFlowStore) Daily(ctx context.Context, venues []string, from, to time.Time) ([]models.MarketFlowPoint, error) {
	return db.MarketFlowDaily(ctx, venues, from, to)
}

func (mongoFundFlowStore) Coverage(ctx context.Context, venues []string, windowStart time.Time) (models.MarketFlowCoverage, error) {
	return db.MarketFlowCoverage(ctx, venues, windowStart)
}

type marketVenueInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Symbol     string `json:"symbol"`
	QuoteAsset string `json:"quoteAsset"`
}

// marketSizeBands reports the thresholds a response was classified with, so
// the UI can label the bands with real numbers instead of implying the
// venue publishes this split.
type marketSizeBands struct {
	MediumFrom float64 `json:"mediumFrom"`
	LargeFrom  float64 `json:"largeFrom"`
	QuoteAsset string  `json:"quoteAsset"`
}

type marketFundFlowResponse struct {
	Venue        marketVenueInfo   `json:"venue"`
	Venues       []marketVenueInfo `json:"venues"`
	Window       string            `json:"window"`
	Windows      []string          `json:"windows"`
	WindowStart  int64             `json:"windowStart"`
	WindowEnd    int64             `json:"windowEnd"`
	SeriesStepMs int64             `json:"seriesStepMs"`
	// Daily bars span UTC calendar days, including the current partial
	// day. DailyStart is inclusive and DailyEnd is exclusive.
	DailyDays  int                       `json:"dailyDays"`
	DailyStart int64                     `json:"dailyStart"`
	DailyEnd   int64                     `json:"dailyEnd"`
	Bands      marketSizeBands           `json:"bands"`
	Buckets    []models.MarketFlowBucket `json:"buckets"`
	Totals     models.MarketFlowBucket   `json:"totals"`
	Series     []models.MarketFlowPoint  `json:"series"`
	Daily      []models.MarketFlowPoint  `json:"daily"`
	Coverage   models.MarketFlowCoverage `json:"coverage"`
}

func venueInfo(venue marketdata.Venue) marketVenueInfo {
	return marketVenueInfo{
		ID:         venue.ID(),
		Name:       venue.Name(),
		Symbol:     venue.Symbol(),
		QuoteAsset: venue.QuoteAsset(),
	}
}

func allVenueInfo(registry *marketdata.Registry) marketVenueInfo {
	first := registry.Default()
	return marketVenueInfo{
		ID:         marketdata.AllVenueID,
		Name:       "All venues",
		Symbol:     first.Symbol(),
		QuoteAsset: first.QuoteAsset(),
	}
}

type fundFlowSelection struct {
	info       marketVenueInfo
	venueIDs   []string
	thresholds marketdata.SizeThresholds
}

func resolveFundFlowSelection(registry *marketdata.Registry, requested string) (fundFlowSelection, bool) {
	allVenues := registry.All()
	multiVenue := len(allVenues) > 1

	if requested == "" {
		if multiVenue {
			ids := make([]string, 0, len(allVenues))
			for _, v := range allVenues {
				ids = append(ids, v.ID())
			}
			return fundFlowSelection{
				info:       allVenueInfo(registry),
				venueIDs:   ids,
				thresholds: registry.Default().SizeThresholds(),
			}, true
		}
		v := registry.Default()
		return fundFlowSelection{
			info:       venueInfo(v),
			venueIDs:   []string{v.ID()},
			thresholds: v.SizeThresholds(),
		}, true
	}

	if requested == marketdata.AllVenueID && multiVenue {
		ids := make([]string, 0, len(allVenues))
		for _, v := range allVenues {
			ids = append(ids, v.ID())
		}
		return fundFlowSelection{
			info:       allVenueInfo(registry),
			venueIDs:   ids,
			thresholds: registry.Default().SizeThresholds(),
		}, true
	}

	resolved, ok := registry.ByID(requested)
	if !ok {
		return fundFlowSelection{}, false
	}
	return fundFlowSelection{
		info:       venueInfo(resolved),
		venueIDs:   []string{resolved.ID()},
		thresholds: resolved.SizeThresholds(),
	}, true
}

// handleMarketFundFlow serves GET /market/fundflow.
func handleMarketFundFlow(c *gin.Context) {
	newMarketFundFlowHandler(venueRegistry, mongoFundFlowStore{}, routeCache)(c)
}

func newMarketFundFlowHandler(
	registry *marketdata.Registry,
	store fundFlowStore,
	responseCache *cache.TTLCache,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		selection, ok := resolveFundFlowSelection(registry, strings.TrimSpace(c.Query("venue")))
		if !ok {
			expected := registry.IDs()
			if len(registry.All()) > 1 {
				expected = append([]string{marketdata.AllVenueID}, expected...)
			}
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "unknown venue; expected one of " + strings.Join(expected, ", "),
			})
			return
		}

		windowID := c.Query("window")
		if windowID == "" {
			windowID = defaultFundFlowWindow
		}
		window, ok := lookupFundFlowWindow(windowID)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid window; expected one of " + strings.Join(fundFlowWindowIDs(), ", "),
			})
			return
		}

		key := "market:fundflow:" + selection.info.ID + ":" + window.ID
		value, err := responseCache.GetOrComputeContext(
			c.Request.Context(),
			key,
			marketFundFlowCacheTTL,
			func() (interface{}, error) {
				return buildFundFlowResponse(registry, store, selection, window)
			},
		)
		if err != nil {
			if c.Request.Context().Err() != nil {
				return
			}
			log.Printf("market fund flow (%s/%s): %v", selection.info.ID, window.ID, err)
			respondInternal(c)
			return
		}
		response, ok := value.(marketFundFlowResponse)
		if !ok {
			log.Printf("market fund flow cache returned unexpected type %T", value)
			respondInternal(c)
			return
		}
		c.JSON(http.StatusOK, response)
	}
}

func buildFundFlowResponse(
	registry *marketdata.Registry,
	store fundFlowStore,
	selection fundFlowSelection,
	window fundFlowWindow,
) (marketFundFlowResponse, error) {
	// The rollup reads stored rows only, so it uses its own budget rather
	// than a caller's: one client disconnecting must not abandon a result
	// other waiters on the same cache key are blocked on.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	end := time.Now().UTC()
	start := end.Add(-window.Duration)
	dailyStart := end.Truncate(24*time.Hour).AddDate(0, 0, -(window.DailyDays - 1))

	buckets, err := store.Buckets(ctx, selection.venueIDs, start, end)
	if err != nil {
		return marketFundFlowResponse{}, err
	}
	series, err := store.Series(ctx, selection.venueIDs, start, end, window.Step)
	if err != nil {
		return marketFundFlowResponse{}, err
	}
	daily, err := store.Daily(ctx, selection.venueIDs, dailyStart, end)
	if err != nil {
		return marketFundFlowResponse{}, err
	}
	coverage, err := store.Coverage(ctx, selection.venueIDs, start)
	if err != nil {
		return marketFundFlowResponse{}, err
	}

	allVenues := registry.All()
	venues := make([]marketVenueInfo, 0, len(allVenues)+1)
	if len(allVenues) > 1 {
		venues = append(venues, allVenueInfo(registry))
	}
	for _, known := range allVenues {
		venues = append(venues, venueInfo(known))
	}

	return marketFundFlowResponse{
		Venue:        selection.info,
		Venues:       venues,
		Window:       window.ID,
		Windows:      fundFlowWindowIDs(),
		WindowStart:  start.UnixMilli(),
		WindowEnd:    end.UnixMilli(),
		SeriesStepMs: window.Step.Milliseconds(),
		DailyDays:    window.DailyDays,
		DailyStart:   dailyStart.UnixMilli(),
		DailyEnd:     end.UnixMilli(),
		Bands: marketSizeBands{
			MediumFrom: selection.thresholds.Medium,
			LargeFrom:  selection.thresholds.Large,
			QuoteAsset: selection.info.QuoteAsset,
		},
		Buckets:  buckets,
		Totals:   sumFlowBuckets(buckets),
		Series:   series,
		Daily:    daily,
		Coverage: coverage,
	}, nil
}

// sumFlowBuckets folds the bands into a total row. Net is recomputed from
// the summed sides rather than by adding the per-band nets, so the total
// stays consistent with its own buy and sell columns.
func sumFlowBuckets(buckets []models.MarketFlowBucket) models.MarketFlowBucket {
	total := models.MarketFlowBucket{Bucket: "total"}
	for _, bucket := range buckets {
		total.BuyQuantity += bucket.BuyQuantity
		total.SellQuantity += bucket.SellQuantity
		total.BuyQuote += bucket.BuyQuote
		total.SellQuote += bucket.SellQuote
		total.BuyTradeCount += bucket.BuyTradeCount
		total.SellTradeCount += bucket.SellTradeCount
	}
	total.NetQuantity = total.BuyQuantity - total.SellQuantity
	total.NetQuote = total.BuyQuote - total.SellQuote
	return total
}
