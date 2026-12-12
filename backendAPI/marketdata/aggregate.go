package marketdata

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	AllVenueID   = "all"
	AllVenueName = "Aggregated"

	VenueStatusOK          = "ok"
	VenueStatusUnavailable = "unavailable"

	aggregatedTradesLimit = 100
)

// VenueFetchError records a single venue failure during multi-venue aggregation.
type VenueFetchError struct {
	VenueID string
	Err     error
}

// AggregateOrderBooks fetches every venue in parallel and merges all healthy
// snapshots into one combined QRLUSDT order book. Partial failures degrade
// gracefully: if at least one venue succeeds, the merged snapshot is returned
// along with the per-venue errors and status entries so callers can log and
// surface the degraded source. If every venue fails, err is non-nil.
func AggregateOrderBooks(ctx context.Context, venues []Venue) (OrderBookSnapshot, []VenueFetchError, error) {
	if len(venues) == 0 {
		return OrderBookSnapshot{}, nil, errors.New("cannot aggregate zero venues")
	}

	type fetchOutcome struct {
		venue    Venue
		snapshot OrderBookSnapshot
		err      error
	}

	outcomes := make([]fetchOutcome, len(venues))
	var wg sync.WaitGroup
	for i, venue := range venues {
		wg.Add(1)
		go func(index int, v Venue) {
			defer wg.Done()
			snap, err := v.FetchOrderBook(ctx)
			outcomes[index] = fetchOutcome{venue: v, snapshot: snap, err: err}
		}(i, venue)
	}
	wg.Wait()

	statuses := make([]OrderBookVenueStatus, 0, len(outcomes))
	healthy := make([]fetchOutcome, 0, len(outcomes))
	var venueErrs []VenueFetchError

	for _, outcome := range outcomes {
		if outcome.err != nil {
			venueErrs = append(venueErrs, VenueFetchError{VenueID: outcome.venue.ID(), Err: outcome.err})
			statuses = append(statuses, OrderBookVenueStatus{
				ID:     outcome.venue.ID(),
				Name:   outcome.venue.Name(),
				Symbol: outcome.venue.Symbol(),
				Status: VenueStatusUnavailable,
			})
			continue
		}
		healthy = append(healthy, outcome)
		statuses = append(statuses, buildVenueStatus(outcome.venue, outcome.snapshot))
	}

	if len(healthy) == 0 {
		parts := make([]string, 0, len(venueErrs))
		for _, ve := range venueErrs {
			parts = append(parts, fmt.Sprintf("%s: %v", ve.VenueID, ve.Err))
		}
		return OrderBookSnapshot{}, venueErrs, fmt.Errorf("all market venues failed: %s", strings.Join(parts, "; "))
	}

	snapshots := make([]OrderBookSnapshot, 0, len(healthy))
	venueIDs := make([]string, 0, len(healthy))
	for _, h := range healthy {
		snapshots = append(snapshots, h.snapshot)
		venueIDs = append(venueIDs, h.venue.ID())
	}

	fetchedAt := earliestTimestamp(snapshots)
	bids := mergeOrderBookLevels(snapshots, true)
	asks := mergeOrderBookLevels(snapshots, false)
	trades := mergeRecentTrades(snapshots, venueIDs, aggregatedTradesLimit)
	ticker := aggregateTickers(snapshots)

	symbol := healthy[0].venue.Symbol()
	if symbol == "" {
		symbol = MEXCSymbol
	}

	return OrderBookSnapshot{
		Venue:        AllVenueName,
		VenueID:      AllVenueID,
		Symbol:       symbol,
		FetchedAt:    fetchedAt,
		LastUpdateID: 0,
		Venues:       statuses,
		Bids:         bids,
		Asks:         asks,
		RecentTrades: trades,
		Ticker:       ticker,
	}, venueErrs, nil
}

// SingleVenueStatus builds the Venues status entry for a single-venue response.
func SingleVenueStatus(venue Venue, snapshot OrderBookSnapshot) OrderBookVenueStatus {
	return buildVenueStatus(venue, snapshot)
}

func buildVenueStatus(venue Venue, snapshot OrderBookSnapshot) OrderBookVenueStatus {
	status := OrderBookVenueStatus{
		ID:         venue.ID(),
		Name:       venue.Name(),
		Symbol:     venue.Symbol(),
		Status:     VenueStatusOK,
		Last:       stringPtrIfNonEmpty(snapshot.Ticker.Last),
		BaseVolume: stringPtrIfNonEmpty(snapshot.Ticker.BaseVolume),
	}
	if snapshot.Ticker.QuoteVolume != nil {
		v := *snapshot.Ticker.QuoteVolume
		status.QuoteVolume = &v
	}
	if len(snapshot.Bids) > 0 {
		v := snapshot.Bids[0].Price
		status.BestBid = &v
	}
	if len(snapshot.Asks) > 0 {
		v := snapshot.Asks[0].Price
		status.BestAsk = &v
	}
	return status
}

func stringPtrIfNonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	v := value
	return &v
}

func earliestTimestamp(snapshots []OrderBookSnapshot) time.Time {
	var earliest time.Time
	for _, snap := range snapshots {
		if snap.FetchedAt.IsZero() {
			continue
		}
		if earliest.IsZero() || snap.FetchedAt.Before(earliest) {
			earliest = snap.FetchedAt
		}
	}
	if earliest.IsZero() {
		return time.Now().UTC()
	}
	return earliest
}

func mergeOrderBookLevels(snapshots []OrderBookSnapshot, bids bool) []PriceLevel {
	type accumulator struct {
		sum   *big.Rat
		scale int
	}
	byPrice := make(map[string]*accumulator)

	for _, snap := range snapshots {
		source := snap.Asks
		if bids {
			source = snap.Bids
		}
		for _, level := range source {
			qty, ok := new(big.Rat).SetString(level.Quantity)
			if !ok || qty.Sign() <= 0 {
				continue
			}
			scale := decimalFracLen(level.Quantity)
			acc, exists := byPrice[level.Price]
			if !exists {
				byPrice[level.Price] = &accumulator{sum: qty, scale: scale}
				continue
			}
			acc.sum.Add(acc.sum, qty)
			if scale > acc.scale {
				acc.scale = scale
			}
		}
	}

	merged := make([]PriceLevel, 0, len(byPrice))
	for price, acc := range byPrice {
		if acc.sum.Sign() <= 0 {
			continue
		}
		merged = append(merged, PriceLevel{
			Price:    price,
			Quantity: formatRat(acc.sum, acc.scale),
		})
	}

	sort.Slice(merged, func(i, j int) bool {
		cmp := compareUnsignedDecimals(merged[i].Price, merged[j].Price)
		if bids {
			return cmp > 0
		}
		return cmp < 0
	})
	return merged
}

func mergeRecentTrades(snapshots []OrderBookSnapshot, venueIDs []string, limit int) []Trade {
	total := 0
	for _, snap := range snapshots {
		total += len(snap.RecentTrades)
	}
	merged := make([]Trade, 0, total)
	for i, snap := range snapshots {
		venueID := venueIDs[i]
		for _, trade := range snap.RecentTrades {
			if trade.Venue == "" {
				trade.Venue = venueID
			}
			prefix := trade.Venue + ":"
			if !strings.HasPrefix(trade.ID, prefix) {
				trade.ID = prefix + trade.ID
			}
			merged = append(merged, trade)
		}
	}

	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Time != merged[j].Time {
			return merged[i].Time > merged[j].Time
		}
		return merged[i].ID < merged[j].ID
	})

	if limit > 0 && len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

func aggregateTickers(snapshots []OrderBookSnapshot) Ticker {
	if len(snapshots) == 1 {
		return snapshots[0].Ticker
	}

	var high, low string
	baseSum := new(big.Rat)
	baseScale := 0
	quoteSum := new(big.Rat)
	quoteScale := 0
	allHaveQuote := true

	type venueWeight struct {
		last       *big.Rat
		open       *big.Rat
		baseVolume *big.Rat
	}
	weights := make([]venueWeight, 0, len(snapshots))
	totalWeight := new(big.Rat)

	for _, snap := range snapshots {
		t := snap.Ticker
		if t.High != "" && t.High != "0" {
			if high == "" || compareUnsignedDecimals(t.High, high) > 0 {
				high = t.High
			}
		}
		if t.Low != "" && t.Low != "0" {
			if low == "" || compareUnsignedDecimals(t.Low, low) < 0 {
				low = t.Low
			}
		}

		vol, ok := new(big.Rat).SetString(t.BaseVolume)
		if !ok || vol.Sign() < 0 {
			vol = new(big.Rat)
		}
		baseSum.Add(baseSum, vol)
		if s := decimalFracLen(t.BaseVolume); s > baseScale {
			baseScale = s
		}

		if t.QuoteVolume == nil {
			allHaveQuote = false
		} else if allHaveQuote {
			qv, qok := new(big.Rat).SetString(*t.QuoteVolume)
			if qok && qv.Sign() >= 0 {
				quoteSum.Add(quoteSum, qv)
				if s := decimalFracLen(*t.QuoteVolume); s > quoteScale {
					quoteScale = s
				}
			} else {
				allHaveQuote = false
			}
		}

		lastRat, lok := new(big.Rat).SetString(t.Last)
		if !lok || lastRat.Sign() <= 0 {
			continue
		}
		var openRat *big.Rat
		if pctRat, pok := new(big.Rat).SetString(t.ChangePercent); pok {
			denom := new(big.Rat).Add(big.NewRat(1, 1), pctRat)
			if denom.Sign() > 0 {
				openRat = new(big.Rat).Quo(lastRat, denom)
			}
		}
		weights = append(weights, venueWeight{last: lastRat, open: openRat, baseVolume: vol})
		totalWeight.Add(totalWeight, vol)
	}

	if high == "" {
		high = "0"
	}
	if low == "" {
		low = "0"
	}

	useEqualWeights := totalWeight.Sign() == 0
	weightedLastNum := new(big.Rat)
	weightedLastDen := new(big.Rat)
	weightedOpenNum := new(big.Rat)
	weightedOpenDen := new(big.Rat)

	for _, entry := range weights {
		w := entry.baseVolume
		if useEqualWeights {
			w = big.NewRat(1, 1)
		}
		if w.Sign() <= 0 {
			continue
		}
		weightedLastNum.Add(weightedLastNum, new(big.Rat).Mul(entry.last, w))
		weightedLastDen.Add(weightedLastDen, w)
		if entry.open != nil && entry.open.Sign() > 0 {
			weightedOpenNum.Add(weightedOpenNum, new(big.Rat).Mul(entry.open, w))
			weightedOpenDen.Add(weightedOpenDen, w)
		}
	}

	lastStr := "0"
	changeStr := "0"
	changePctStr := "0"
	if weightedLastDen.Sign() > 0 {
		avgLast := new(big.Rat).Quo(weightedLastNum, weightedLastDen)
		lastStr = formatRat(avgLast, 8)
		if weightedOpenDen.Sign() > 0 {
			avgOpen := new(big.Rat).Quo(weightedOpenNum, weightedOpenDen)
			if avgOpen.Sign() > 0 {
				diff := new(big.Rat).Sub(avgLast, avgOpen)
				rate := new(big.Rat).Quo(diff, avgOpen)
				changeStr = formatRat(diff, 8)
				changePctStr = formatRat(rate, 6)
			}
		}
	}

	var quoteVolume *string
	if allHaveQuote {
		qv := formatRat(quoteSum, quoteScale)
		quoteVolume = &qv
	}

	return Ticker{
		High:          high,
		Low:           low,
		Last:          lastStr,
		Change:        changeStr,
		ChangePercent: changePctStr,
		BaseVolume:    formatRat(baseSum, baseScale),
		QuoteVolume:   quoteVolume,
	}
}
