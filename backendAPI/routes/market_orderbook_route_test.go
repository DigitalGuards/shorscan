package routes

import (
	"backendAPI/cache"
	"backendAPI/marketdata"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type stubOrderBookVenue struct {
	mu       sync.Mutex
	id       string
	name     string
	calls    int
	snapshot marketdata.OrderBookSnapshot
	err      error
}

func (s *stubOrderBookVenue) ID() string         { return s.id }
func (s *stubOrderBookVenue) Name() string       { return s.name }
func (s *stubOrderBookVenue) Symbol() string     { return marketdata.MEXCSymbol }
func (s *stubOrderBookVenue) QuoteAsset() string { return marketdata.MEXCQuoteAsset }
func (s *stubOrderBookVenue) SizeThresholds() marketdata.SizeThresholds {
	return marketdata.SizeThresholds{Medium: 10, Large: 100}
}
func (s *stubOrderBookVenue) FetchTrades(context.Context) ([]marketdata.Trade, error) {
	return s.snapshot.RecentTrades, s.err
}
func (s *stubOrderBookVenue) FetchOrderBook(context.Context) (marketdata.OrderBookSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.snapshot, s.err
}
func (s *stubOrderBookVenue) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func makeVenueSnapshot(venue, venueID, bidPrice, bidQty, askPrice, askQty, baseVol, quoteVol string, tradeTime int64, fetchedAt time.Time) marketdata.OrderBookSnapshot {
	qv := quoteVol
	return marketdata.OrderBookSnapshot{
		Venue:        venue,
		VenueID:      venueID,
		Symbol:       marketdata.MEXCSymbol,
		FetchedAt:    fetchedAt,
		LastUpdateID: 42,
		Bids:         []marketdata.PriceLevel{{Price: bidPrice, Quantity: bidQty}},
		Asks:         []marketdata.PriceLevel{{Price: askPrice, Quantity: askQty}},
		RecentTrades: []marketdata.Trade{{
			ID:            "trade-1",
			Venue:         venueID,
			Price:         bidPrice,
			Quantity:      "1",
			QuoteQuantity: bidPrice,
			Time:          tradeTime,
			AggressorSide: "buy",
		}},
		Ticker: marketdata.Ticker{
			High:          askPrice,
			Low:           bidPrice,
			Last:          bidPrice,
			Change:        "0.005",
			ChangePercent: "0.0066",
			BaseVolume:    baseVol,
			QuoteVolume:   &qv,
		},
	}
}

func TestMarketOrderBookRouteAggregatesAndCachesSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fetchedAt := time.Date(2026, time.August, 9, 12, 0, 0, 0, time.UTC)

	mexc := &stubOrderBookVenue{
		id:       "mexc",
		name:     "MEXC",
		snapshot: makeVenueSnapshot("MEXC", "mexc", "0.75", "10", "0.76", "12", "100", "75", 1000, fetchedAt),
	}
	biconomy := &stubOrderBookVenue{
		id:       "biconomy",
		name:     "Biconomy",
		snapshot: makeVenueSnapshot("Biconomy", "biconomy", "0.75", "15", "0.77", "20", "200", "150", 2000, fetchedAt),
	}
	registry, err := marketdata.NewRegistry(mexc, biconomy)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	router := gin.New()
	router.GET("/market/orderbook", newMarketOrderBookHandler(registry, cache.New()))

	for i := 0; i < 2; i++ {
		request := httptest.NewRequest(http.MethodGet, "/market/orderbook?symbol=BTCUSDT&url=http://example.invalid", nil)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200; body = %s", i+1, response.Code, response.Body.String())
		}
		var got marketdata.OrderBookSnapshot
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatalf("request %d response JSON error = %v", i+1, err)
		}
		if got.Symbol != marketdata.MEXCSymbol || got.Venue != marketdata.AllVenueName || got.VenueID != marketdata.AllVenueID {
			t.Errorf("request %d identity = %#v, want aggregated QRLUSDT", i+1, got)
		}
		if len(got.Bids) != 1 || got.Bids[0].Price != "0.75" || got.Bids[0].Quantity != "25" {
			t.Errorf("request %d bids = %#v, want summed level 0.75 x 25", i+1, got.Bids)
		}
		if len(got.Asks) != 2 || got.Asks[0].Price != "0.76" || got.Asks[1].Price != "0.77" {
			t.Errorf("request %d asks = %#v", i+1, got.Asks)
		}
		if got.Ticker.BaseVolume != "300" || got.Ticker.QuoteVolume == nil || *got.Ticker.QuoteVolume != "225" {
			t.Errorf("request %d ticker = %#v", i+1, got.Ticker)
		}
		if len(got.Venues) != 2 || got.Venues[0].ID != "mexc" || got.Venues[1].ID != "biconomy" {
			t.Errorf("request %d venues = %#v", i+1, got.Venues)
		}
	}
	if mexc.callCount() != 1 || biconomy.callCount() != 1 {
		t.Fatalf("fetch calls = %d/%d, want 1/1 within cache TTL", mexc.callCount(), biconomy.callCount())
	}

	// Single-venue query uses its own cache entry and queries only that venue.
	request := httptest.NewRequest(http.MethodGet, "/market/orderbook?venue=biconomy", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("biconomy status = %d, want 200", response.Code)
	}
	var bicGot marketdata.OrderBookSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &bicGot); err != nil {
		t.Fatalf("decode biconomy: %v", err)
	}
	if bicGot.Venue != "Biconomy" || bicGot.VenueID != "biconomy" || len(bicGot.Bids) != 1 || bicGot.Bids[0].Quantity != "15" {
		t.Errorf("biconomy response = %#v", bicGot)
	}
	if mexc.callCount() != 1 || biconomy.callCount() != 2 {
		t.Fatalf("calls after single-venue query = %d/%d, want 1/2", mexc.callCount(), biconomy.callCount())
	}
}

func TestMarketOrderBookRouteRejectsUnknownVenue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fetchedAt := time.Date(2026, time.August, 9, 12, 0, 0, 0, time.UTC)
	mexc := &stubOrderBookVenue{id: "mexc", name: "MEXC", snapshot: makeVenueSnapshot("MEXC", "mexc", "0.75", "10", "0.76", "12", "100", "75", 1000, fetchedAt)}
	biconomy := &stubOrderBookVenue{id: "biconomy", name: "Biconomy", snapshot: makeVenueSnapshot("Biconomy", "biconomy", "0.75", "15", "0.77", "20", "200", "150", 2000, fetchedAt)}
	registry, err := marketdata.NewRegistry(mexc, biconomy)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	router := gin.New()
	router.GET("/market/orderbook", newMarketOrderBookHandler(registry, cache.New()))

	request := httptest.NewRequest(http.MethodGet, "/market/orderbook?venue=unknown", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unknown venue status = %d, want 400", response.Code)
	}
	if mexc.callCount() != 0 || biconomy.callCount() != 0 {
		t.Error("unknown venue must not trigger upstream fetches")
	}
}

func TestMarketOrderBookRouteDegradesOnSingleVenueFailureAndMapsFullFailureToBadGateway(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fetchedAt := time.Date(2026, time.August, 9, 12, 0, 0, 0, time.UTC)

	t.Run("partial degradation returns 200 with healthy venue", func(t *testing.T) {
		mexc := &stubOrderBookVenue{
			id:       "mexc",
			name:     "MEXC",
			snapshot: makeVenueSnapshot("MEXC", "mexc", "0.75", "10", "0.76", "12", "100", "75", 1000, fetchedAt),
		}
		biconomy := &stubOrderBookVenue{
			id:   "biconomy",
			name: "Biconomy",
			err:  errors.New("biconomy timeout"),
		}
		registry, err := marketdata.NewRegistry(mexc, biconomy)
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		router := gin.New()
		router.GET("/market/orderbook", newMarketOrderBookHandler(registry, cache.New()))

		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/market/orderbook", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", response.Code, response.Body.String())
		}
		var got marketdata.OrderBookSnapshot
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(got.Venues) != 2 || got.Venues[0].Status != marketdata.VenueStatusOK || got.Venues[1].Status != marketdata.VenueStatusUnavailable {
			t.Errorf("venues = %#v", got.Venues)
		}
	})

	t.Run("all venues failing maps to 502 with failure backoff", func(t *testing.T) {
		mexc := &stubOrderBookVenue{id: "mexc", name: "MEXC", err: errors.New("upstream unavailable")}
		biconomy := &stubOrderBookVenue{id: "biconomy", name: "Biconomy", err: errors.New("upstream unavailable")}
		registry, err := marketdata.NewRegistry(mexc, biconomy)
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		router := gin.New()
		router.GET("/market/orderbook", newMarketOrderBookHandler(registry, cache.New()))

		for i := 0; i < 2; i++ {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/market/orderbook", nil))
			if response.Code != http.StatusBadGateway {
				t.Fatalf("request %d status = %d, want 502; body = %s", i+1, response.Code, response.Body.String())
			}
			if got, want := response.Body.String(), `{"error":"market data temporarily unavailable"}`; got != want {
				t.Fatalf("request %d body = %q, want %q", i+1, got, want)
			}
			if got := response.Header().Get("Retry-After"); got != "3" {
				t.Fatalf("request %d Retry-After = %q, want 3", i+1, got)
			}
		}
		if mexc.callCount() != 1 || biconomy.callCount() != 1 {
			t.Fatalf("fetch calls = %d/%d, want 1/1 during failure backoff", mexc.callCount(), biconomy.callCount())
		}
	})
}
