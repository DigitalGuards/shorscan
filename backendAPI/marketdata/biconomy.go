package marketdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	BiconomyVenue      = "Biconomy"
	BiconomyVenueID    = "biconomy"
	BiconomySymbol     = "QRLUSDT"
	BiconomyQuoteAsset = "USDT"
	BiconomyAPIBaseURL = "https://api.biconomy.com"

	// Biconomy uses underscore-separated symbols on its REST endpoints while
	// ShorScan exposes the canonical QRLUSDT pair across venues.
	biconomyAPISymbol = "QRL_USDT"

	// Biconomy size bands match MEXC's USDT notional thresholds so combined
	// fund-flow rollups share one consistent classification.
	biconomyMediumThresholdUSDT = 10
	biconomyLargeThresholdUSDT  = 100

	biconomyDepthPath   = "/api/v3/depth"
	biconomyTradesPath  = "/api/v3/trades"
	biconomyTickersPath = "/api/v3/tickers"

	biconomyDepthLimit       = 200
	biconomyTradesLimit      = 100
	biconomyTapeLimit        = 500
	biconomyMaxDepthLevels   = 500
	biconomyMaxTradesEntries = 500
	biconomyMaxTickerBytes   = 64 << 10
)

// BiconomyClient fetches the three fixed public Biconomy v3 endpoints for QRL_USDT.
// The base URL is constructor-injected for local httptest servers; production
// always constructs it with BiconomyAPIBaseURL.
type BiconomyClient struct {
	baseURL    *url.URL
	httpClient *http.Client
}

// NewBiconomyClient constructs a client for a trusted Biconomy base URL.
// Pass nil for httpClient to use the bounded production client.
func NewBiconomyClient(baseURL string, httpClient *http.Client) (*BiconomyClient, error) {
	u, client, err := prepareVenueClient(BiconomyVenue, baseURL, httpClient)
	if err != nil {
		return nil, err
	}
	return &BiconomyClient{baseURL: u, httpClient: client}, nil
}

func (c *BiconomyClient) ID() string         { return BiconomyVenueID }
func (c *BiconomyClient) Name() string       { return BiconomyVenue }
func (c *BiconomyClient) Symbol() string     { return BiconomySymbol }
func (c *BiconomyClient) QuoteAsset() string { return BiconomyQuoteAsset }

func (c *BiconomyClient) SizeThresholds() SizeThresholds {
	return SizeThresholds{Medium: biconomyMediumThresholdUSDT, Large: biconomyLargeThresholdUSDT}
}

type biconomyEnvelope[T any] struct {
	Code    *int   `json:"code"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

type biconomyDepthData struct {
	Bids [][]string `json:"bids"`
	Asks [][]string `json:"asks"`
}

type biconomyTradeResponse struct {
	ID     json.RawMessage `json:"id"`
	Time   int64           `json:"time"`
	Price  string          `json:"price"`
	Amount string          `json:"amount"`
	Type   string          `json:"type"`
}

type biconomyTickerResponse struct {
	Symbol string  `json:"symbol"`
	Last   string  `json:"last"`
	High   string  `json:"high"`
	Low    string  `json:"low"`
	Vol    string  `json:"vol"`
	Deal   *string `json:"deal"`
	Change string  `json:"change"`
}

// FetchTrades returns Biconomy's retained public trade tape for QRL_USDT.
func (c *BiconomyClient) FetchTrades(ctx context.Context) ([]Trade, error) {
	var envelope biconomyEnvelope[[]biconomyTradeResponse]
	if err := c.fetchJSON(ctx, biconomyTradesPath, biconomyTapeLimit, maxTapeBodyBytes, &envelope); err != nil {
		return nil, err
	}
	if err := validateBiconomyEnvelope(biconomyTradesPath, envelope.Code, envelope.Message); err != nil {
		return nil, err
	}
	if envelope.Data == nil {
		return nil, errors.New("Biconomy trades response data must be an array")
	}
	return normalizeBiconomyTrades(envelope.Data, biconomyMaxTradesEntries)
}

// FetchOrderBook fetches Biconomy depth, recent trades, and 24-hour ticker in
// parallel under ctx.
func (c *BiconomyClient) FetchOrderBook(ctx context.Context) (OrderBookSnapshot, error) {
	var depthEnv biconomyEnvelope[*biconomyDepthData]
	var tradesEnv biconomyEnvelope[[]biconomyTradeResponse]
	var tickerEnv biconomyEnvelope[[]biconomyTickerResponse]

	g, fetchCtx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return c.fetchJSON(fetchCtx, biconomyDepthPath, biconomyDepthLimit, maxDepthBodyBytes, &depthEnv)
	})
	g.Go(func() error {
		return c.fetchJSON(fetchCtx, biconomyTradesPath, biconomyTradesLimit, maxTradesBodyBytes, &tradesEnv)
	})
	g.Go(func() error {
		return c.fetchJSON(fetchCtx, biconomyTickersPath, 0, biconomyMaxTickerBytes, &tickerEnv)
	})
	if err := g.Wait(); err != nil {
		return OrderBookSnapshot{}, err
	}

	if err := validateBiconomyEnvelope(biconomyDepthPath, depthEnv.Code, depthEnv.Message); err != nil {
		return OrderBookSnapshot{}, err
	}
	if depthEnv.Data == nil || depthEnv.Data.Bids == nil || depthEnv.Data.Asks == nil {
		return OrderBookSnapshot{}, errors.New("Biconomy depth response is missing bids or asks")
	}
	if err := validateBiconomyEnvelope(biconomyTradesPath, tradesEnv.Code, tradesEnv.Message); err != nil {
		return OrderBookSnapshot{}, err
	}
	if tradesEnv.Data == nil {
		return OrderBookSnapshot{}, errors.New("Biconomy trades response data must be an array")
	}
	if err := validateBiconomyEnvelope(biconomyTickersPath, tickerEnv.Code, tickerEnv.Message); err != nil {
		return OrderBookSnapshot{}, err
	}

	bids, err := normalizeLevels(BiconomyVenue, "bids", depthEnv.Data.Bids, true, biconomyMaxDepthLevels)
	if err != nil {
		return OrderBookSnapshot{}, err
	}
	asks, err := normalizeLevels(BiconomyVenue, "asks", depthEnv.Data.Asks, false, biconomyMaxDepthLevels)
	if err != nil {
		return OrderBookSnapshot{}, err
	}
	normalizedTrades, err := normalizeBiconomyTrades(tradesEnv.Data, biconomyMaxTradesEntries)
	if err != nil {
		return OrderBookSnapshot{}, err
	}
	normalizedTicker, err := normalizeBiconomyTicker(tickerEnv.Data)
	if err != nil {
		return OrderBookSnapshot{}, err
	}

	return OrderBookSnapshot{
		Venue:        BiconomyVenue,
		VenueID:      BiconomyVenueID,
		Symbol:       BiconomySymbol,
		FetchedAt:    time.Now().UTC(),
		LastUpdateID: 0,
		Bids:         bids,
		Asks:         asks,
		RecentTrades: normalizedTrades,
		Ticker:       normalizedTicker,
	}, nil
}

func validateBiconomyEnvelope(endpoint string, code *int, message string) error {
	if code == nil {
		return fmt.Errorf("Biconomy %s response is missing code", endpoint)
	}
	if *code != 0 {
		return fmt.Errorf("Biconomy %s returned code %d: %s", endpoint, *code, strings.TrimSpace(message))
	}
	return nil
}

func (c *BiconomyClient) fetchJSON(
	ctx context.Context,
	endpoint string,
	limit int,
	maxBodyBytes int64,
	target interface{},
) error {
	u := *c.baseURL
	u.Path = endpoint
	query := u.Query()
	query.Set("symbol", biconomyAPISymbol)
	if limit > 0 {
		query.Set("limit", fmt.Sprintf("%d", limit))
	}
	u.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("build Biconomy %s request: %w", endpoint, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ShorScan-MarketData/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch Biconomy %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("fetch Biconomy %s: upstream returned HTTP %d", endpoint, resp.StatusCode)
	}
	if resp.ContentLength > maxBodyBytes {
		return fmt.Errorf("fetch Biconomy %s: response exceeds %d bytes", endpoint, maxBodyBytes)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return fmt.Errorf("read Biconomy %s response: %w", endpoint, err)
	}
	if int64(len(body)) > maxBodyBytes {
		return fmt.Errorf("fetch Biconomy %s: response exceeds %d bytes", endpoint, maxBodyBytes)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decode Biconomy %s response: %w", endpoint, err)
	}
	return nil
}

func normalizeBiconomyTrades(raw []biconomyTradeResponse, maxEntries int) ([]Trade, error) {
	if len(raw) > maxEntries {
		return nil, fmt.Errorf("Biconomy trades response exceeds %d entries", maxEntries)
	}
	trades := make([]Trade, 0, len(raw))
	syntheticOccurrences := make(map[string]int)
	for i, source := range raw {
		id, err := normalizeTradeID(source.ID)
		if err != nil {
			return nil, fmt.Errorf("Biconomy trade %d id: %w", i, err)
		}
		price, err := normalizeDecimal(source.Price, false)
		if err != nil {
			return nil, fmt.Errorf("Biconomy trade %d price: %w", i, err)
		}
		quantity, err := normalizeDecimal(source.Amount, false)
		if err != nil {
			return nil, fmt.Errorf("Biconomy trade %d amount: %w", i, err)
		}
		quoteQuantity, err := multiplyDecimals(price, quantity)
		if err != nil {
			return nil, fmt.Errorf("Biconomy trade %d quote quantity: %w", i, err)
		}
		if source.Time <= 0 {
			return nil, fmt.Errorf("Biconomy trade %d has an invalid timestamp", i)
		}
		side := strings.ToLower(strings.TrimSpace(source.Type))
		if side != "buy" && side != "sell" {
			return nil, fmt.Errorf("Biconomy trade %d has invalid side %q", i, source.Type)
		}
		if id == "" {
			baseID := syntheticTradeID(source.Time, price, quantity, quoteQuantity, side)
			occurrence := syntheticOccurrences[baseID]
			syntheticOccurrences[baseID] = occurrence + 1
			id = fmt.Sprintf("%s-%d", baseID, occurrence)
		}
		trades = append(trades, Trade{
			ID:            id,
			Venue:         BiconomyVenueID,
			Price:         price,
			Quantity:      quantity,
			QuoteQuantity: quoteQuantity,
			Time:          source.Time,
			AggressorSide: side,
		})
	}
	return trades, nil
}

func normalizeBiconomyTicker(items []biconomyTickerResponse) (Ticker, error) {
	var matched *biconomyTickerResponse
	for i := range items {
		if items[i].Symbol == biconomyAPISymbol {
			matched = &items[i]
			break
		}
	}
	if matched == nil {
		return Ticker{}, fmt.Errorf("Biconomy tickers response missing %s", biconomyAPISymbol)
	}

	high, err := normalizeDecimal(matched.High, false)
	if err != nil {
		return Ticker{}, fmt.Errorf("Biconomy ticker high price: %w", err)
	}
	low, err := normalizeDecimal(matched.Low, false)
	if err != nil {
		return Ticker{}, fmt.Errorf("Biconomy ticker low price: %w", err)
	}
	last, err := normalizeDecimal(matched.Last, false)
	if err != nil {
		return Ticker{}, fmt.Errorf("Biconomy ticker last price: %w", err)
	}
	baseVolume, err := normalizeDecimal(matched.Vol, false)
	if err != nil {
		return Ticker{}, fmt.Errorf("Biconomy ticker base volume: %w", err)
	}
	rawChange := strings.TrimPrefix(strings.TrimSpace(matched.Change), "+")
	changePctUnits, err := normalizeDecimal(rawChange, true)
	if err != nil {
		return Ticker{}, fmt.Errorf("Biconomy ticker change percent: %w", err)
	}

	// Biconomy reports 24h change in percentage points (e.g. "-4.39" for -4.39%),
	// whereas Ticker.ChangePercent uses fractional rate units ("-0.0439").
	changePctRat, ok := new(big.Rat).SetString(changePctUnits)
	if !ok {
		return Ticker{}, errors.New("Biconomy ticker change percent: invalid rational")
	}
	changeRateRat := new(big.Rat).Quo(changePctRat, big.NewRat(100, 1))
	changeRate := formatRat(changeRateRat, decimalFracLen(changePctUnits)+2)

	// Derive absolute 24h change from last and fractional change rate:
	// open = last / (1 + rate), change = last - open.
	changeAbs := "0"
	lastRat, _ := new(big.Rat).SetString(last)
	onePlusRate := new(big.Rat).Add(big.NewRat(1, 1), changeRateRat)
	if lastRat != nil && onePlusRate.Sign() > 0 {
		openRat := new(big.Rat).Quo(lastRat, onePlusRate)
		diffRat := new(big.Rat).Sub(lastRat, openRat)
		changeAbs = formatRat(diffRat, 8)
	}

	var quoteVolume *string
	if matched.Deal != nil && strings.TrimSpace(*matched.Deal) != "" {
		v, err := normalizeDecimal(strings.TrimSpace(*matched.Deal), false)
		if err != nil {
			return Ticker{}, fmt.Errorf("Biconomy ticker quote volume: %w", err)
		}
		quoteVolume = &v
	}

	return Ticker{
		High:          high,
		Low:           low,
		Last:          last,
		Change:        changeAbs,
		ChangePercent: changeRate,
		BaseVolume:    baseVolume,
		QuoteVolume:   quoteVolume,
	}, nil
}

func decimalFracLen(value string) int {
	if idx := strings.IndexByte(value, '.'); idx >= 0 {
		return len(value) - idx - 1
	}
	return 0
}

func multiplyDecimals(a, b string) (string, error) {
	ra, ok := new(big.Rat).SetString(a)
	if !ok {
		return "", errors.New("invalid decimal factor")
	}
	rb, ok := new(big.Rat).SetString(b)
	if !ok {
		return "", errors.New("invalid decimal factor")
	}
	product := new(big.Rat).Mul(ra, rb)
	scale := decimalFracLen(a) + decimalFracLen(b)
	if scale > 18 {
		scale = 18
	}
	return formatRat(product, scale), nil
}

func formatRat(r *big.Rat, precision int) string {
	if r == nil || r.Sign() == 0 {
		return "0"
	}
	if precision < 0 {
		precision = 0
	}
	raw := r.FloatString(precision)
	if precision > 0 {
		raw = strings.TrimRight(raw, "0")
		raw = strings.TrimRight(raw, ".")
	}
	if raw == "-0" || raw == "" {
		return "0"
	}
	return raw
}
