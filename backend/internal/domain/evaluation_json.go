package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/money"

// Shared numeric shaping helpers for evaluation results. Go is the owner
// of these helpers.

// roundCents rounds one amount to cents with the shared money rule
// (shortest-representation, half away from zero).
func roundCents(amount float64) float64 {
	return money.Round(amount)
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
