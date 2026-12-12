package marketdata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBiconomyClientFetchOrderBook(t *testing.T) {
	var mu sync.Mutex
	requestCounts := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requestCounts[r.URL.Path]++
		mu.Unlock()

		if got := r.URL.Query().Get("symbol"); got != biconomyAPISymbol {
			t.Errorf("symbol query = %q, want %q", got, biconomyAPISymbol)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept header = %q, want application/json", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case biconomyDepthPath:
			if got := r.URL.Query().Get("limit"); got != "200" {
				t.Errorf("depth limit = %q, want 200", got)
			}
			fmt.Fprint(w, `{
				"code": 0,
				"message": "Success",
				"data": {
					"bids": [["1.70000", "117.64"], ["1.70516", "22.70"]],
					"asks": [["1.78897", "3080"], ["1.74999", "500.00"]]
				}
			}`)
		case biconomyTradesPath:
			if got := r.URL.Query().Get("limit"); got != "100" {
				t.Errorf("trades limit = %q, want 100", got)
			}
			fmt.Fprint(w, `{
				"code": 0,
				"message": "Success",
				"data": [
					{"id": 6765884400, "time": 1797084090448, "price": "1.70", "amount": "196.47", "type": "BUY"},
					{"id": 6765884213, "time": 1797084053158, "price": "1.70297", "amount": "3.53", "type": "SELL"}
				]
			}`)
		case biconomyTickersPath:
			if got := r.URL.Query().Get("limit"); got != "" {
				t.Errorf("ticker limit = %q, want empty", got)
			}
			fmt.Fprint(w, `{
				"code": 0,
				"message": "Success",
				"data": [{
					"symbol": "QRL_USDT",
					"last": "1.70",
					"high": "1.9600",
					"low": "1.65",
					"vol": "22725.80",
					"deal": "40947.0340964",
					"change": "-4.39"
				}]
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewBiconomyClient(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewBiconomyClient() error = %v", err)
	}
	started := time.Now().UTC()
	snapshot, err := client.FetchOrderBook(context.Background())
	if err != nil {
		t.Fatalf("FetchOrderBook() error = %v", err)
	}

	if snapshot.Venue != BiconomyVenue || snapshot.VenueID != BiconomyVenueID || snapshot.Symbol != BiconomySymbol {
		t.Fatalf("identity = %q/%q/%q, want %q/%q/%q",
			snapshot.Venue, snapshot.VenueID, snapshot.Symbol,
			BiconomyVenue, BiconomyVenueID, BiconomySymbol)
	}
	if snapshot.FetchedAt.Before(started) || snapshot.FetchedAt.After(time.Now().UTC()) {
		t.Fatalf("fetchedAt = %s, want current UTC time", snapshot.FetchedAt)
	}
	if len(snapshot.Bids) != 2 ||
		snapshot.Bids[0] != (PriceLevel{Price: "1.70516", Quantity: "22.7"}) ||
		snapshot.Bids[1] != (PriceLevel{Price: "1.7", Quantity: "117.64"}) {
		t.Errorf("bids = %#v, want normalized descending levels", snapshot.Bids)
	}
	if len(snapshot.Asks) != 2 ||
		snapshot.Asks[0] != (PriceLevel{Price: "1.74999", Quantity: "500"}) ||
		snapshot.Asks[1] != (PriceLevel{Price: "1.78897", Quantity: "3080"}) {
		t.Errorf("asks = %#v, want normalized ascending levels", snapshot.Asks)
	}
	if len(snapshot.RecentTrades) != 2 {
		t.Fatalf("recentTrades = %d, want 2", len(snapshot.RecentTrades))
	}
	if got := snapshot.RecentTrades[0]; got.ID != "6765884400" ||
		got.Venue != BiconomyVenueID ||
		got.Price != "1.7" ||
		got.Quantity != "196.47" ||
		got.QuoteQuantity != "333.999" ||
		got.AggressorSide != "buy" {
		t.Errorf("recentTrades[0] = %#v", got)
	}
	if got := snapshot.RecentTrades[1]; got.ID != "6765884213" ||
		got.AggressorSide != "sell" ||
		got.QuoteQuantity != "6.0114841" {
		t.Errorf("recentTrades[1] = %#v", got)
	}
	if snapshot.Ticker.High != "1.96" ||
		snapshot.Ticker.Low != "1.65" ||
		snapshot.Ticker.Last != "1.7" ||
		snapshot.Ticker.ChangePercent != "-0.0439" ||
		snapshot.Ticker.BaseVolume != "22725.8" ||
		snapshot.Ticker.QuoteVolume == nil || *snapshot.Ticker.QuoteVolume != "40947.0340964" {
		t.Errorf("ticker = %#v", snapshot.Ticker)
	}
	if !strings.HasPrefix(snapshot.Ticker.Change, "-0.078") {
		t.Errorf("ticker.Change = %q, want approximately -0.07805...", snapshot.Ticker.Change)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{biconomyDepthPath, biconomyTradesPath, biconomyTickersPath} {
		if requestCounts[path] != 1 {
			t.Errorf("request count for %s = %d, want 1", path, requestCounts[path])
		}
	}
}

func TestBiconomyClientFetchTrades(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != biconomyTradesPath {
			t.Errorf("path = %q, want %q", r.URL.Path, biconomyTradesPath)
		}
		if got := r.URL.Query().Get("limit"); got != "500" {
			t.Errorf("limit = %q, want 500", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"code": 0,
			"message": "Success",
			"data": [
				{"id": 101, "time": 1797084090448, "price": "1.7", "amount": "10", "type": "BUY"},
				{"id": null, "time": 1797084090000, "price": "1.69", "amount": "5", "type": "SELL"}
			]
		}`)
	}))
	defer server.Close()

	client, err := NewBiconomyClient(server.URL, server.Client())
	if err != nil {
		t.Fatalf("NewBiconomyClient: %v", err)
	}
	trades, err := client.FetchTrades(context.Background())
	if err != nil {
		t.Fatalf("FetchTrades: %v", err)
	}
	if len(trades) != 2 {
		t.Fatalf("trades = %d, want 2", len(trades))
	}
	if trades[0].ID != "101" || trades[0].QuoteQuantity != "17" || trades[0].AggressorSide != "buy" {
		t.Errorf("trades[0] = %#v", trades[0])
	}
	if trades[1].ID == "" || trades[1].QuoteQuantity != "8.45" || trades[1].AggressorSide != "sell" {
		t.Errorf("trades[1] = %#v", trades[1])
	}
}

func TestBiconomyClientRejectsInvalidResponses(t *testing.T) {
	tests := []struct {
		name        string
		badPath     string
		badResponse func(http.ResponseWriter)
		wantError   string
	}{
		{
			name:    "non-zero api code",
			badPath: biconomyDepthPath,
			badResponse: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"code":10127,"message":"rate limited","data":null}`)
			},
			wantError: "returned code 10127",
		},
		{
			name:    "missing code",
			badPath: biconomyDepthPath,
			badResponse: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"data":{"bids":[],"asks":[]}}`)
			},
			wantError: "missing code",
		},
		{
			name:    "missing symbol in tickers",
			badPath: biconomyTickersPath,
			badResponse: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"code":0,"message":"Success","data":[{"symbol":"BTC_USDT","last":"100","high":"110","low":"90","vol":"10","deal":"1000","change":"1.5"}]}`)
			},
			wantError: "missing QRL_USDT",
		},
		{
			name:    "invalid trade side",
			badPath: biconomyTradesPath,
			badResponse: func(w http.ResponseWriter) {
				fmt.Fprint(w, `{"code":0,"message":"Success","data":[{"id":1,"time":1797084090448,"price":"1.7","amount":"1","type":"UNKNOWN"}]}`)
			},
			wantError: "invalid side",
		},
		{
			name:    "http 503",
			badPath: biconomyTickersPath,
			badResponse: func(w http.ResponseWriter) {
				w.WriteHeader(http.StatusServiceUnavailable)
			},
			wantError: "upstream returned HTTP 503",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == tc.badPath {
					tc.badResponse(w)
					return
				}
				writeValidBiconomyResponse(w, r.URL.Path)
			}))
			defer server.Close()

			client, err := NewBiconomyClient(server.URL, server.Client())
			if err != nil {
				t.Fatalf("NewBiconomyClient: %v", err)
			}
			_, err = client.FetchOrderBook(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("FetchOrderBook() error = %v, want substring %q", err, tc.wantError)
			}
		})
	}
}

func TestBiconomyClientRejectsRedirectsAndHonorsCancellation(t *testing.T) {
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid"+r.URL.Path, http.StatusFound)
	}))
	defer redirector.Close()

	client, err := NewBiconomyClient(redirector.URL, redirector.Client())
	if err != nil {
		t.Fatalf("NewBiconomyClient: %v", err)
	}
	if _, err := client.FetchOrderBook(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("FetchOrderBook() error = %v, want rejected redirect", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	slowClient, err := NewBiconomyClient(slow.URL, slow.Client())
	if err != nil {
		t.Fatalf("NewBiconomyClient: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = slowClient.FetchOrderBook(ctx)
	if err == nil || (!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)) {
		t.Fatalf("FetchOrderBook() error = %v, want context cancellation", err)
	}
}

func writeValidBiconomyResponse(w http.ResponseWriter, path string) {
	switch path {
	case biconomyDepthPath:
		fmt.Fprint(w, `{"code":0,"message":"Success","data":{"bids":[["1.70","10"]],"asks":[["1.75","20"]]}}`)
	case biconomyTradesPath:
		fmt.Fprint(w, `{"code":0,"message":"Success","data":[{"id":1,"time":1797084090448,"price":"1.70","amount":"5","type":"BUY"}]}`)
	case biconomyTickersPath:
		fmt.Fprint(w, `{"code":0,"message":"Success","data":[{"symbol":"QRL_USDT","last":"1.70","high":"1.80","low":"1.60","vol":"100","deal":"170","change":"2.5"}]}`)
	default:
		http.Error(w, "unexpected path", http.StatusNotFound)
	}
}
