package types

import (
	"encoding/json"
	"testing"
)

func TestAmountInputBindingWireUnion(t *testing.T) {
	cases := []struct {
		name string
		wire string
		want AmountInputBinding
	}{
		{
			name: "literal",
			wire: `{"source":"literal","value":42.5}`,
			want: AmountInputBinding{Source: AmountInputSourceLiteral, Value: 42.5},
		},
		{
			name: "provider with empty arguments",
			wire: `{"source":"provider","provider":"account-balance","arguments":{}}`,
			want: AmountInputBinding{Source: AmountInputSourceProvider, Provider: "account-balance", Arguments: map[string]any{}},
		},
		{
			name: "provider with arguments",
			wire: `{"source":"provider","provider":"growth-factor","arguments":{"annualGrowthRate":0.03}}`,
			want: AmountInputBinding{Source: AmountInputSourceProvider, Provider: "growth-factor", Arguments: map[string]any{"annualGrowthRate": 0.03}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got AmountInputBinding
			if err := json.Unmarshal([]byte(tc.wire), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if err := got.Validate(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var original, roundTrip any
			if err := json.Unmarshal([]byte(tc.wire), &original); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &roundTrip); err != nil {
				t.Fatal(err)
			}
			originalJSON, _ := json.Marshal(original)
			roundTripJSON, _ := json.Marshal(roundTrip)
			if string(originalJSON) != string(roundTripJSON) {
				t.Fatalf("wire changed: got %s, want %s", encoded, tc.wire)
			}
		})
	}
}

func TestAmountInputBindingRejectsInvalidShapes(t *testing.T) {
	for _, wire := range []string{
		`{}`,
		`null`,
		`{"source":"unknown","value":1}`,
		`{"source":"literal"}`,
		`{"source":"literal","value":null}`,
		`{"source":"literal","value":"1"}`,
		`{"source":"literal","value":1,"provider":"account-balance"}`,
		`{"source":"literal","value":1,"arguments":{}}`,
		`{"source":"provider","provider":"account-balance"}`,
		`{"source":"provider","provider":"account-balance","arguments":null}`,
		`{"source":"provider","provider":"account-balance","arguments":{},"value":1}`,
		`{"source":"provider","provider":"","arguments":{}}`,
		`{"source":"literal","value":1,"surprise":true}`,
	} {
		t.Run(wire, func(t *testing.T) {
			var binding AmountInputBinding
			if err := json.Unmarshal([]byte(wire), &binding); err == nil {
				t.Fatalf("accepted invalid binding %s", wire)
			}
		})
	}
}

func TestAmountInputBindingValidateRejectsMixedGoValues(t *testing.T) {
	for _, binding := range []AmountInputBinding{
		{},
		{Source: "other"},
		{Source: AmountInputSourceLiteral, Value: "1"},
		{Source: AmountInputSourceLiteral, Value: 1.0, Provider: "model-value"},
		{Source: AmountInputSourceProvider},
		{Source: AmountInputSourceProvider, Provider: "model-value", Value: 1.0},
	} {
		if err := binding.Validate(); err == nil {
			t.Fatalf("accepted invalid binding %+v", binding)
		}
	}
}
