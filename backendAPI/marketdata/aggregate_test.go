package marketdata

import (
	"context"
	"errors"
	"testing"
	"time"
)

type mockBookVenue struct {
	id       string
	name     string
	snapshot OrderBookSnapshot
	err      error
}

func (m mockBookVenue) ID() string                     { return m.id }
func (m mockBookVenue) Name() string                   { return m.name }
func (m mockBookVenue) Symbol() string                 { return "QRLUSDT" }
func (m mockBookVenue) QuoteAsset() string             { return "USDT" }
func (m mockBookVenue) SizeThresholds() SizeThresholds { return SizeThresholds{Medium: 10, Large: 100} }
func (m mockBookVenue) FetchTrades(context.Context) ([]Trade, error) {
	return m.snapshot.RecentTrades, m.err
}
func (m mockBookVenue) FetchOrderBook(context.Context) (OrderBookSnapshot, error) {
	return m.snapshot, m.err
}

func TestAggregateOrderBooksMergesLevelsTradesAndTickers(t *testing.T) {
	t1 := time.Date(2026, time.December, 12, 17, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, time.December, 12, 17, 0, 1, 0, time.UTC)
	qvMexc := "700"
	qvBic := "340"

	mexc := mockBookVenue{
		id:   "mexc",
		name: "MEXC",
		snapshot: OrderBookSnapshot{
			Venue:     "MEXC",
			VenueID:   "mexc",
			Symbol:    "QRLUSDT",
			FetchedAt: t1,
			Bids: []PriceLevel{
				{Price: "1.7", Quantity: "100.25"},
				{Price: "1.68", Quantity: "50"},
			},
			Asks: []PriceLevel{
				{Price: "1.69", Quantity: "10"},
				{Price: "1.75", Quantity: "200"},
			},
			RecentTrades: []Trade{
				{ID: "m1", Venue: "mexc", Price: "1.69", Quantity: "10", QuoteQuantity: "16.9", Time: 2000, AggressorSide: "buy"},
				{ID: "m2", Venue: "mexc", Price: "1.68", Quantity: "5", QuoteQuantity: "8.4", Time: 1000, AggressorSide: "sell"},
			},
			Ticker: Ticker{
				High:          "1.77",
				Low:           "1.66",
				Last:          "1.68",
				Change:        "0.08",
				ChangePercent: "0.05",
				BaseVolume:    "400",
				QuoteVolume:   &qvMexc,
			},
		},
	}

	biconomy := mockBookVenue{
		id:   "biconomy",
		name: "Biconomy",
		snapshot: OrderBookSnapshot{
			Venue:     "Biconomy",
			VenueID:   "biconomy",
			Symbol:    "QRLUSDT",
			FetchedAt: t2,
			Bids: []PriceLevel{
				{Price: "1.705", Quantity: "25"},
				{Price: "1.7", Quantity: "117.75"},
			},
			Asks: []PriceLevel{
				{Price: "1.75", Quantity: "300.5"},
			},
			RecentTrades: []Trade{
				{ID: "b1", Venue: "biconomy", Price: "1.7", Quantity: "20", QuoteQuantity: "34", Time: 3000, AggressorSide: "buy"},
				{ID: "b2", Venue: "biconomy", Price: "1.71", Quantity: "2", QuoteQuantity: "3.42", Time: 1500, AggressorSide: "sell"},
			},
			Ticker: Ticker{
				High:          "1.96",
				Low:           "1.7",
				Last:          "1.74",
				Change:        "-0.08",
				ChangePercent: "-0.05",
				BaseVolume:    "200",
				QuoteVolume:   &qvBic,
			},
		},
	}

	snap, venueErrs, err := AggregateOrderBooks(context.Background(), []Venue{mexc, biconomy})
	if err != nil {
		t.Fatalf("AggregateOrderBooks() error = %v", err)
	}
	if len(venueErrs) != 0 {
		t.Fatalf("venueErrs = %v, want empty", venueErrs)
	}
	if snap.Venue != AllVenueName || snap.VenueID != AllVenueID || snap.Symbol != "QRLUSDT" {
		t.Errorf("identity = %q/%q/%q", snap.Venue, snap.VenueID, snap.Symbol)
	}
	if !snap.FetchedAt.Equal(t1) {
		t.Errorf("fetchedAt = %s, want earliest %s", snap.FetchedAt, t1)
	}
	if len(snap.Venues) != 2 || snap.Venues[0].Status != VenueStatusOK || snap.Venues[1].Status != VenueStatusOK {
		t.Fatalf("venues = %#v", snap.Venues)
	}

	// Bids: 1.705 (25), 1.7 (100.25 + 117.75 = 218), 1.68 (50)
	wantBids := []PriceLevel{
		{Price: "1.705", Quantity: "25"},
		{Price: "1.7", Quantity: "218"},
		{Price: "1.68", Quantity: "50"},
	}
	if len(snap.Bids) != len(wantBids) {
		t.Fatalf("bids = %#v, want %#v", snap.Bids, wantBids)
	}
	for i := range wantBids {
		if snap.Bids[i] != wantBids[i] {
			t.Errorf("bids[%d] = %#v, want %#v", i, snap.Bids[i], wantBids[i])
		}
	}

	// Asks: 1.69 (10), 1.75 (200 + 300.5 = 500.5)
	wantAsks := []PriceLevel{
		{Price: "1.69", Quantity: "10"},
		{Price: "1.75", Quantity: "500.5"},
	}
	if len(snap.Asks) != len(wantAsks) {
		t.Fatalf("asks = %#v, want %#v", snap.Asks, wantAsks)
	}
	for i := range wantAsks {
		if snap.Asks[i] != wantAsks[i] {
			t.Errorf("asks[%d] = %#v, want %#v", i, snap.Asks[i], wantAsks[i])
		}
	}

	// Trades sorted newest first with venue-namespaced IDs
	if len(snap.RecentTrades) != 4 {
		t.Fatalf("trades = %d, want 4", len(snap.RecentTrades))
	}
	wantTradeIDs := []string{"biconomy:b1", "mexc:m1", "biconomy:b2", "mexc:m2"}
	for i, wantID := range wantTradeIDs {
		if snap.RecentTrades[i].ID != wantID {
			t.Errorf("trade[%d].ID = %q, want %q", i, snap.RecentTrades[i].ID, wantID)
		}
	}

	// Ticker: high=1.96, low=1.66, baseVolume=600, quoteVolume=1040,
	// volume-weighted last = (1.68*400 + 1.74*200)/600 = 1.7
	if snap.Ticker.High != "1.96" || snap.Ticker.Low != "1.66" || snap.Ticker.Last != "1.7" ||
		snap.Ticker.BaseVolume != "600" || snap.Ticker.QuoteVolume == nil || *snap.Ticker.QuoteVolume != "1040" {
		t.Errorf("ticker = %#v", snap.Ticker)
	}
}

func TestAggregateOrderBooksDegradesGracefullyWhenOneVenueFails(t *testing.T) {
	qv := "500"
	mexc := mockBookVenue{
		id:   "mexc",
		name: "MEXC",
		snapshot: OrderBookSnapshot{
			Venue:     "MEXC",
			VenueID:   "mexc",
			Symbol:    "QRLUSDT",
			FetchedAt: time.Now().UTC(),
			Bids:      []PriceLevel{{Price: "1.68", Quantity: "10"}},
			Asks:      []PriceLevel{{Price: "1.69", Quantity: "12"}},
			Ticker: Ticker{
				High: "1.7", Low: "1.6", Last: "1.68",
				Change: "0.01", ChangePercent: "0.006", BaseVolume: "300", QuoteVolume: &qv,
			},
		},
	}
	down := mockBookVenue{
		id:   "biconomy",
		name: "Biconomy",
		err:  errors.New("timeout"),
	}

	snap, venueErrs, err := AggregateOrderBooks(context.Background(), []Venue{mexc, down})
	if err != nil {
		t.Fatalf("partial failure must not fail the snapshot: %v", err)
	}
	if len(venueErrs) != 1 || venueErrs[0].VenueID != "biconomy" {
		t.Fatalf("venueErrs = %#v, want biconomy failure", venueErrs)
	}
	if len(snap.Venues) != 2 || snap.Venues[0].Status != VenueStatusOK || snap.Venues[1].Status != VenueStatusUnavailable {
		t.Fatalf("venues = %#v", snap.Venues)
	}
	if len(snap.Bids) != 1 || snap.Bids[0].Price != "1.68" {
		t.Errorf("bids = %#v, want healthy venue bids", snap.Bids)
	}
}

func TestAggregateOrderBooksFailsWhenEveryVenueFails(t *testing.T) {
	v1 := mockBookVenue{id: "mexc", name: "MEXC", err: errors.New("502")}
	v2 := mockBookVenue{id: "biconomy", name: "Biconomy", err: errors.New("503")}
	_, venueErrs, err := AggregateOrderBooks(context.Background(), []Venue{v1, v2})
	if err == nil {
		t.Fatal("expected error when every venue fails")
	}
	if len(venueErrs) != 2 {
		t.Errorf("venueErrs = %d, want 2", len(venueErrs))
	}
}
