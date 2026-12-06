package domain

import "math"

// Shared numeric shaping helpers for evaluation results. Go is the owner
// of these helpers.

func roundCents(amount float64) float64 {
	return math.Round(amount*100) / 100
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
