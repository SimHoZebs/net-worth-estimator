package money

import (
	"encoding/json"
	"math"
	"testing"
)

// TestCentsParityTable pins the shared backend/frontend parity table: the
// frontend roundMoney tests carry these exact cases.
func TestCentsParityTable(t *testing.T) {
	cases := []struct {
		name  string
		value float64
		cents int64
	}{
		{"positive half cent", 1.005, 101},
		{"negative half cent", -1.005, -101},
		{"2675 half cent", 2.675, 268},
		{"negative 2675 half cent", -2.675, -268},
		{"sum of tenths", 0.1 + 0.2, 30},
		{"negative sum", -(0.1 + 0.2), -30},
		{"rounds down below half", 1.004, 100},
		{"rounds up above half", 1.006, 101},
		{"exact cents", 60.20, 6020},
		{"whole dollars", 42, 4200},
		{"zero", 0, 0},
		{"negative zero", math.Copysign(0, -1), 0},
		{"sub-half negative", -0.004, 0},
		{"half cent up", 0.005, 1},
		{"negative half cent up magnitude", -0.005, -1},
		{"carry across dollars", 9.995, 1000},
		{"carry across magnitude", 999.995, 100000},
		{"large exact", 123456789.12, 12345678912},
		{"boundary 1e13", 1e13, 1000000000000000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cents, ok := Cents(tc.value)
			if !ok {
				t.Fatalf("Cents(%v) ok=false, want %d", tc.value, tc.cents)
			}
			if cents != tc.cents {
				t.Fatalf("Cents(%v) = %d, want %d", tc.value, cents, tc.cents)
			}
			want := float64(tc.cents) / 100
			if got := Round(tc.value); got != want {
				t.Fatalf("Round(%v) = %v, want %v", tc.value, got, want)
			}
		})
	}
}

// TestCentsRejectsOutOfDomain pins ok=false for non-finite and over-bound
// input, and that Round passes such values through unchanged.
func TestCentsRejectsOutOfDomain(t *testing.T) {
	for _, v := range []float64{math.Inf(1), math.Inf(-1), math.NaN(), 1e13 + 1, -1e13 - 1, 1e20} {
		if cents, ok := Cents(v); ok {
			t.Fatalf("Cents(%v) = %d, true; want ok=false", v, cents)
		}
		if got := Round(v); got != v && !(math.IsNaN(got) && math.IsNaN(v)) {
			t.Fatalf("Round(%v) = %v, want passthrough", v, got)
		}
	}
}

// TestCentsFromJSONLiterals pins decoding behaviour: values decoded from
// JSON literals round over their shortest representation, so 1.005 and
// 2.675 (which are slightly below the decimal in binary) still round up.
func TestCentsFromJSONLiterals(t *testing.T) {
	cases := []struct {
		literal string
		cents   int64
	}{
		{`1.005`, 101},
		{`-1.005`, -101},
		{`2.675`, 268},
		{`0.30000000000000004`, 30},
		{`10000000000000`, 1000000000000000},
		{`-0.004`, 0},
	}
	for _, tc := range cases {
		var v float64
		if err := json.Unmarshal([]byte(tc.literal), &v); err != nil {
			t.Fatal(err)
		}
		cents, ok := Cents(v)
		if !ok || cents != tc.cents {
			t.Fatalf("Cents(json %s) = %d, %v; want %d, true", tc.literal, cents, ok, tc.cents)
		}
	}
}

// TestRoundNegativeZero pins -0 normalization: Round(-0.004) is +0, and its
// sign bit is clear so JSON renders 0, never -0.
func TestRoundNegativeZero(t *testing.T) {
	got := Round(math.Copysign(0, -1))
	if got != 0 || math.Signbit(got) {
		t.Fatalf("Round(-0) = %v (signbit %v), want +0", got, math.Signbit(got))
	}
	got = Round(-0.004)
	if got != 0 || math.Signbit(got) {
		t.Fatalf("Round(-0.004) = %v (signbit %v), want +0", got, math.Signbit(got))
	}
}

func BenchmarkRound(b *testing.B) {
	values := []float64{1.005, -2.675, 0.1 + 0.2, 123456.789, 999.995}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Round(values[i%len(values)])
	}
}

func BenchmarkCents(b *testing.B) {
	values := []float64{1.005, -2.675, 0.1 + 0.2, 123456.789, 999.995}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = Cents(values[i%len(values)])
	}
}
