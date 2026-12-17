package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func claim(date string, cents int64) ClaimedAmount {
	return ClaimedAmount{OccurrenceDate: date, Cents: cents}
}

func TestClaimedAverageTable(t *testing.T) {
	cfg := DefaultClaimedAverageConfig
	const fallback = 999.0
	const before = "2026-12-01"
	cases := []struct {
		name   string
		claims []ClaimedAmount
		want   float64
	}{
		{name: "no claims falls back", claims: nil, want: fallback},
		{name: "single claim falls back", claims: []ClaimedAmount{claim("2026-01-01", 10000)}, want: fallback},
		{
			name: "steady amounts",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-03-01", 10000), claim("2026-04-01", 10000),
			},
			want: 100,
		},
		{
			name: "one spike excluded",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-03-01", 25000), claim("2026-04-01", 10000),
				claim("2026-05-01", 10000), claim("2026-06-01", 10000),
			},
			want: 100,
		},
		{
			name: "one low spike excluded",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-03-01", 1000), claim("2026-04-01", 10000),
				claim("2026-05-01", 10000), claim("2026-06-01", 10000),
			},
			want: 100,
		},
		{
			name: "two spikes in window with allowance one both included",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-03-01", 10000), claim("2026-04-01", 10000),
				claim("2026-05-01", 20000), claim("2026-06-01", 20000),
			},
			want: 800.0 / 6.0, // (100+100+100+100+200+200)/6; two spikes > allowance: none excluded
		},
		{
			name: "genuine price change moves the average",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-03-01", 15000), claim("2026-04-01", 15000),
				claim("2026-05-01", 15000), claim("2026-06-01", 15000),
			},
			want: 800.0 / 6.0, // two claims at old level count as spikes; count > allowance: none excluded
		},
		{
			name: "drift bill creeping up",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10500),
				claim("2026-03-01", 11000), claim("2026-04-01", 11500),
				claim("2026-05-01", 12000), claim("2026-06-01", 12500),
			},
			want: 112.5,
		},
		{
			name: "window only uses last six before D",
			claims: []ClaimedAmount{
				claim("2026-01-01", 999999), claim("2026-02-01", 10000),
				claim("2026-03-01", 10000), claim("2026-04-01", 10000),
				claim("2026-05-01", 10000), claim("2026-06-01", 10000),
				claim("2026-07-01", 10000),
			},
			want: 100, // oldest huge claim drops out of the last-six window
		},
		{
			name: "claims on or after D are ignored",
			claims: []ClaimedAmount{
				claim("2026-01-01", 10000), claim("2026-02-01", 10000),
				claim("2026-12-01", 999999), // on D
				claim("2026-12-02", 999999), // after D
			},
			want: 100,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClaimedAverage(tc.claims, before, fallback, cfg)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("ClaimedAverage = %v, want %v", got, tc.want)
			}
		})
	}
}

// Inputs are sorted by occurrence date by contract; equal occurrence dates
// keep stable insertion order.
func TestClaimedAverageEqualOccurrenceDateStableOrder(t *testing.T) {
	cfg := DefaultClaimedAverageConfig
	claims := []ClaimedAmount{
		claim("2026-01-01", 10000),
		claim("2026-01-01", 10000),
		claim("2026-02-01", 10000),
		claim("2026-02-01", 10000),
		claim("2026-03-01", 10000),
		claim("2026-04-01", 10000),
	}
	got := ClaimedAverage(claims, "2026-12-01", 999, cfg)
	if got != 100 {
		t.Fatalf("ClaimedAverage = %v, want 100", got)
	}
	// Window of last 2 keeps insertion order on equal dates.
	small := ClaimedAverage(claims, "2026-12-01", 999, ClaimedAverageConfig{WindowSize: 2, SpikeThreshold: 0.25, SpikeAllowance: 1})
	if small != 100 {
		t.Fatalf("ClaimedAverage last-2 = %v, want 100", small)
	}
}

func TestClaimedAverageSpikeBoundary(t *testing.T) {
	cfg := DefaultClaimedAverageConfig
	// Exactly 25% away from median is not a spike ("more than 25%").
	got := ClaimedAverage([]ClaimedAmount{
		claim("2026-01-01", 10000), claim("2026-02-01", 10000),
		claim("2026-03-01", 10000), claim("2026-04-01", 10000),
		claim("2026-05-01", 12500),
	}, "2026-12-01", 999, cfg)
	want := (10000.0*4 + 12500.0) / 5 / 100
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("exactly-25%% claim = %v, want %v", got, want)
	}
	// More than 25% away is a spike; one spike is excluded.
	got = ClaimedAverage([]ClaimedAmount{
		claim("2026-01-01", 10000), claim("2026-02-01", 10000),
		claim("2026-03-01", 10000), claim("2026-04-01", 10000),
		claim("2026-05-01", 12501),
	}, "2026-12-01", 999, cfg)
	if math.Abs(got-100) > 1e-9 {
		t.Fatalf("over-25%% claim = %v, want 100 with spike excluded", got)
	}
}

func TestClaimedAmountsByScheduleFilters(t *testing.T) {
	acc := "checking"
	amount := func(v string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": v}, Inputs: map[string]types.AmountInputBinding{}}
	}
	claimed := types.TransactionClaim{ScheduleID: "sub", OccurrenceDate: "2026-01-01"}
	transactions := []types.Transaction{
		{ID: "ok", Name: "x", SourceAccountID: &acc, Amount: amount("108"), Enabled: true, Claim: &claimed},
		{ID: "pending", Name: "x", SourceAccountID: &acc, Amount: amount("112"), Enabled: true, Pending: true, Claim: &claimed},
		{ID: "void", Name: "x", SourceAccountID: &acc, Amount: amount("112"), Enabled: true, Void: true, Claim: &claimed},
		{ID: "disabled", Name: "x", SourceAccountID: &acc, Amount: amount("112"), Enabled: false, Claim: &claimed},
		{ID: "unclaimed", Name: "x", SourceAccountID: &acc, Amount: amount("112"), Enabled: true},
		{ID: "nonliteral", Name: "x", SourceAccountID: &acc, Amount: amount("1 + 2"), Enabled: true, Claim: &claimed},
		{ID: "zero", Name: "x", SourceAccountID: &acc, Amount: amount("0"), Enabled: true, Claim: &claimed},
	}
	got := ClaimedAmountsBySchedule(transactions)
	claims := got["sub"]
	// The settled ok row and the pending enabled claimed row both count;
	// void, disabled, unclaimed, and non-literal rows do not.
	if len(claims) != 2 || claims[0].Cents != 10800 || claims[1].Cents != 11200 {
		t.Fatalf("claims = %+v, want 10800 and 11200 cents", claims)
	}
}

func TestClaimedAmountsByScheduleSortedByOccurrenceDate(t *testing.T) {
	acc := "checking"
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}}
	transactions := []types.Transaction{
		{ID: "b", Name: "x", SourceAccountID: &acc, Amount: amount, Enabled: true, Claim: &types.TransactionClaim{ScheduleID: "sub", OccurrenceDate: "2026-03-01"}},
		{ID: "a", Name: "x", SourceAccountID: &acc, Amount: amount, Enabled: true, Claim: &types.TransactionClaim{ScheduleID: "sub", OccurrenceDate: "2026-01-01"}},
		{ID: "c", Name: "x", SourceAccountID: &acc, Amount: amount, Enabled: true, Claim: &types.TransactionClaim{ScheduleID: "sub", OccurrenceDate: "2026-02-01"}},
	}
	got := ClaimedAmountsBySchedule(transactions)["sub"]
	if len(got) != 3 || got[0].OccurrenceDate != "2026-01-01" || got[1].OccurrenceDate != "2026-02-01" || got[2].OccurrenceDate != "2026-03-01" {
		t.Fatalf("claims not sorted by occurrence date: %+v", got)
	}
}

func claimedAverageAmount(fallback float64) types.TransactionAmountResolution {
	return types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "amount"},
		Inputs: map[string]types.AmountInputBinding{
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{ClaimedAverageFallbackArg: fallback}},
		},
	}
}

func TestClaimedAverageScheduleTightShape(t *testing.T) {
	good := claimedAverageAmount(100)
	if _, ok := claimedAverageSchedule(good); !ok {
		t.Fatalf("well-formed claimed-average schedule rejected")
	}
	bad := []types.TransactionAmountResolution{
		{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}}, // literal
		claimedAverageAmount(0),  // non-positive fallback
		claimedAverageAmount(-5), // negative fallback
		{Resolver: "expression", Config: map[string]any{"expression": "amount * 1.1"}, Inputs: map[string]types.AmountInputBinding{ // surrounding arithmetic
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{ClaimedAverageFallbackArg: 100.0}},
		}},
		{Resolver: "expression", Config: map[string]any{"expression": "amount"}, Inputs: map[string]types.AmountInputBinding{ // missing fallback
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{}},
		}},
		{Resolver: "expression", Config: map[string]any{"expression": "amount + extra"}, Inputs: map[string]types.AmountInputBinding{ // extra input
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{ClaimedAverageFallbackArg: 100.0}},
			"extra":  {Source: types.AmountInputSourceLiteral, Value: 1.0},
		}},
		{Resolver: "expression", Config: map[string]any{"expression": "other"}, Inputs: map[string]types.AmountInputBinding{ // name mismatch
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{ClaimedAverageFallbackArg: 100.0}},
		}},
	}
	for i, amount := range bad {
		if _, ok := claimedAverageSchedule(amount); ok {
			t.Fatalf("bad case %d accepted: %+v", i, amount)
		}
	}
}

func TestClaimedAverageProviderResolution(t *testing.T) {
	def, ok := lookupAmountProvider(ClaimedAverageProvider)
	if !ok {
		t.Fatalf("claimed-average provider not registered")
	}
	if def.volatile {
		t.Fatalf("claimed-average must not be volatile")
	}
	ctx := &AmountProviderContext{
		Date:   "2026-05-01",
		RuleID: "sub",
		ClaimedAmountsBySchedule: map[string][]ClaimedAmount{
			"sub": {claim("2026-01-01", 10800), claim("2026-02-01", 11200), claim("2026-03-01", 11400)},
		},
	}
	args := map[string]types.JsonValue{ClaimedAverageFallbackArg: 100.0}
	got, err := def.resolve(args, ctx)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := (108.0 + 112.0 + 114.0) / 3
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("resolve = %v, want %v", got, want)
	}
	// Claims on or after ctx.Date do not affect the occurrence.
	ctx.ClaimedAmountsBySchedule["sub"] = append(ctx.ClaimedAmountsBySchedule["sub"], claim("2026-05-01", 999999))
	got, err = def.resolve(args, ctx)
	if err != nil {
		t.Fatalf("resolve with later claim: %v", err)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("resolve with later claim = %v, want %v", got, want)
	}
	// Manual transaction (no owning rule): resolves to fallback.
	manual := &AmountProviderContext{Date: "2026-05-01"}
	got, err = def.resolve(args, manual)
	if err != nil {
		t.Fatalf("resolve manual: %v", err)
	}
	if got != 100 {
		t.Fatalf("manual resolve = %v, want fallback 100", got)
	}
	// Fewer than two claims: fallback.
	few := &AmountProviderContext{Date: "2026-05-01", RuleID: "sub", ClaimedAmountsBySchedule: map[string][]ClaimedAmount{"sub": {claim("2026-01-01", 10800)}}}
	got, err = def.resolve(args, few)
	if err != nil {
		t.Fatalf("resolve few claims: %v", err)
	}
	if got != 100 {
		t.Fatalf("few-claims resolve = %v, want fallback 100", got)
	}
	// Missing or non-positive fallback is a validation error.
	for _, args := range []map[string]types.JsonValue{{}, {ClaimedAverageFallbackArg: 0.0}, {ClaimedAverageFallbackArg: -1.0}, {ClaimedAverageFallbackArg: "x"}} {
		if _, err := def.resolve(args, ctx); err == nil {
			t.Fatalf("expected error for args %+v", args)
		}
		if def.validateReferences != nil {
			if err := def.validateReferences(args, &AmountReferenceContext{}); err == nil {
				t.Fatalf("expected validation error for args %+v", args)
			}
		}
	}
}

func TestValidateAmountDescriptorClaimedAverage(t *testing.T) {
	if _, err := ValidateAmountDescriptor(claimedAverageAmount(100), &AmountReferenceContext{}); err != nil {
		t.Fatalf("validate: %v", err)
	}
	// Non-positive fallback rejected.
	if _, err := ValidateAmountDescriptor(claimedAverageAmount(0), &AmountReferenceContext{}); err == nil {
		t.Fatalf("expected validation error for non-positive fallback")
	}
	// On manual transactions validation passes; resolution uses fallback.
	value, err := ResolveTransactionAmountDescriptor(claimedAverageAmount(100), &AmountProviderContext{Date: "2026-05-01"})
	if err != nil {
		t.Fatalf("resolve manual: %v", err)
	}
	if value != 100 {
		t.Fatalf("manual value = %v, want 100", value)
	}
}

func promotionTestTransactions(scheduleID string, amounts ...string) []types.Transaction {
	account := "checking"
	days := []string{"2026-01-15", "2026-02-15", "2026-03-15", "2026-04-15", "2026-05-15", "2026-06-15"}
	transactions := make([]types.Transaction, 0, len(amounts))
	for i, amount := range amounts {
		transaction := autoClaimTestTransaction("tx-promotion", "PAYMENT", days[i], amount, &account)
		transaction.ID = string(rune('a'+i)) + "-tx"
		transaction.Claim = &types.TransactionClaim{ScheduleID: scheduleID, OccurrenceDate: types.IsoDate(days[i])}
		transactions = append(transactions, transaction)
	}
	return transactions
}

func TestClaimedAveragePromotion(t *testing.T) {
	account := "checking"
	literalSchedule := func(amount string) types.Schedule {
		return types.Schedule{
			ID: "util", Name: "Utilities", SourceAccountID: &account,
			Amount: autoClaimTestAmount(amount), Recurrence: monthlyTestRecurrence(),
			StartDate: "2026-01-15", Enabled: true,
		}
	}
	cases := []struct {
		name        string
		schedule    types.Schedule
		amounts     []string
		wantPromote bool
		wantFallbk  float64
	}{
		{
			name:        "fluctuating amounts promote",
			schedule:    literalSchedule("100"),
			amounts:     []string{"90", "120", "95", "125"},
			wantPromote: true,
			wantFallbk:  107.5,
		},
		{
			name:        "level shift promotes at the new level",
			schedule:    literalSchedule("98.92"),
			amounts:     []string{"98.92", "303.06", "303.06"},
			wantPromote: true,
			wantFallbk:  303.06,
		},
		{
			name:        "stable amounts stay literal",
			schedule:    literalSchedule("100"),
			amounts:     []string{"100", "102", "99"},
			wantPromote: false,
		},
		{
			name:        "two claims are not enough",
			schedule:    literalSchedule("100"),
			amounts:     []string{"90", "130"},
			wantPromote: false,
		},
		{
			name:        "equal amounts stay literal",
			schedule:    literalSchedule("100"),
			amounts:     []string{"100", "100", "100"},
			wantPromote: false,
		},
		{
			name: "already claimed-average never re-promotes",
			schedule: types.Schedule{
				ID: "util", Name: "Utilities", SourceAccountID: &account,
				Amount: claimedAverageAmount(100), Recurrence: monthlyTestRecurrence(),
				StartDate: "2026-01-15", Enabled: true,
			},
			amounts:     []string{"90", "120", "95", "125"},
			wantPromote: false,
		},
		{
			name:        "inconsistent amounts do not promote",
			schedule:    literalSchedule("100"),
			amounts:     []string{"90", "100", "300", "320"},
			wantPromote: false,
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			descriptor, fallback, claims, ok := ClaimedAveragePromotion(item.schedule, promotionTestTransactions("util", item.amounts...))
			if ok != item.wantPromote {
				t.Fatalf("promote = %v (fallback %v, claims %d), want %v", ok, fallback, claims, item.wantPromote)
			}
			if !ok {
				return
			}
			if fallback != item.wantFallbk {
				t.Fatalf("fallback = %v, want %v", fallback, item.wantFallbk)
			}
			if claims != len(item.amounts) {
				t.Fatalf("claims = %d, want %d", claims, len(item.amounts))
			}
			if _, isClaimedAverage := claimedAverageSchedule(descriptor); !isClaimedAverage {
				t.Fatalf("descriptor = %+v, want tight claimed-average shape", descriptor)
			}
		})
	}
}
