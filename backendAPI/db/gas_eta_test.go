package db

import (
	"math/big"
	"testing"
)

func TestEstimateInclusion(t *testing.T) {
	const slot = int64(60)
	const head = int64(1_797_818_640)
	limit := big.NewInt(20_000_000)
	fee := big.NewInt(3_125_000_027)
	base := big.NewInt(1_000_000_000)
	txGas := big.NewInt(815_885)
	cases := []struct {
		name      string
		gasAhead  *big.Int
		ownGas    *big.Int
		gasLimit  *big.Int
		feeCap    *big.Int
		baseFee   *big.Int
		now       int64
		wantETA   float64
		wantNil   bool
		wantBlks  int64
		wantBelow bool
	}{
		// The RC1 report: two 815,885-gas txs ahead on a 20M-gas block used
		// to read as 18 blocks (gas used per block was about 95k).
		{name: "small queue fits the next block", gasAhead: big.NewInt(1_631_770), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head + 34, wantETA: 26, wantBlks: 1},
		{name: "empty mempool right after a block", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head, wantETA: 60, wantBlks: 1},
		{name: "head one slot behind rolls to the next boundary", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head + 75, wantETA: 45, wantBlks: 1},
		{name: "clock behind the head", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head - 5, wantETA: 60, wantBlks: 1},
		{name: "queue overflows into a second block", gasAhead: big.NewInt(19_500_000), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head + 10, wantETA: 110, wantBlks: 2},
		{name: "huge queue is bounded", gasAhead: new(big.Int).Lsh(big.NewInt(1), 100), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head + 10, wantETA: 50 + 31*60, wantBlks: maxInclusionBlocks},
		{name: "unknown gas limit assumes one block", gasAhead: big.NewInt(50_000_000), ownGas: txGas, gasLimit: big.NewInt(0), feeCap: fee, baseFee: base, now: head + 30, wantETA: 30, wantBlks: 1},
		{name: "no base fee recorded", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: big.NewInt(1), baseFee: big.NewInt(0), now: head + 1, wantETA: 59, wantBlks: 1},
		{name: "fee cap below base fee", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: big.NewInt(999_999_999), baseFee: base, now: head + 1, wantNil: true, wantBelow: true},
		{name: "stale head withholds the estimate", gasAhead: big.NewInt(0), ownGas: txGas, gasLimit: limit, feeCap: fee, baseFee: base, now: head + 11*slot, wantNil: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := EstimateInclusion(tc.gasAhead, tc.ownGas, tc.gasLimit, tc.feeCap, tc.baseFee, head, slot, tc.now)
			if got.BelowBaseFee != tc.wantBelow {
				t.Fatalf("BelowBaseFee=%t, want %t", got.BelowBaseFee, tc.wantBelow)
			}
			if tc.wantNil {
				if got.EtaSec != nil {
					t.Fatalf("EtaSec=%v, want nil", *got.EtaSec)
				}
				return
			}
			if got.EtaSec == nil || *got.EtaSec != tc.wantETA {
				t.Fatalf("EtaSec=%v, want %v", got.EtaSec, tc.wantETA)
			}
			if got.BlocksAhead != tc.wantBlks {
				t.Fatalf("BlocksAhead=%d, want %d", got.BlocksAhead, tc.wantBlks)
			}
		})
	}
}

func TestEstimateInclusionUnknownTiming(t *testing.T) {
	gas := big.NewInt(21_000)
	for _, tc := range []struct{ lastTs, slot int64 }{{0, 60}, {1_797_818_640, 0}} {
		if got := EstimateInclusion(nil, gas, nil, nil, nil, tc.lastTs, tc.slot, 1_797_818_650); got.EtaSec != nil || got.BelowBaseFee {
			t.Fatalf("lastTs=%d slot=%d: got %+v, want no estimate", tc.lastTs, tc.slot, got)
		}
	}
}

func TestComputeBlockStatsCarriesHeadTimingAndBaseFee(t *testing.T) {
	var newest, older BlockGasSample
	newest.Result.Timestamp = "0x6b28b8d0"
	newest.Result.BaseFeePerGas = "0x3b9aca00"
	older.Result.Timestamp = "0x6b28b894"
	stats := ComputeBlockStats([]BlockGasSample{newest, older})
	if stats.LastTimestamp != 0x6b28b8d0 {
		t.Fatalf("LastTimestamp=%d", stats.LastTimestamp)
	}
	if stats.LastBaseFee.Cmp(big.NewInt(1_000_000_000)) != 0 {
		t.Fatalf("LastBaseFee=%s", stats.LastBaseFee)
	}
	if stats.AvgBlockTimeSec != 60 {
		t.Fatalf("AvgBlockTimeSec=%v", stats.AvgBlockTimeSec)
	}
	if empty := ComputeBlockStats(nil); empty.LastTimestamp != 0 || empty.LastBaseFee == nil || empty.LastBaseFee.Sign() != 0 {
		t.Fatalf("empty stats: %+v", empty)
	}
}
