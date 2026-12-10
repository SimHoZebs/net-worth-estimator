package types

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// MaxFinancialProfileMoney is the supported upper bound, in dollars, for
// money amounts on the financial profile. Huma tags spell the same number;
// profile validation, the Safe Spending split, and callers share it.
const MaxFinancialProfileMoney = 1e15

// ProfileCity is the canonical city record stored on a financial profile.
// The server re-derives every field except GeonameID from the bundled city
// dataset; client-sent text is ignored.
type ProfileCity struct {
	GeonameID   int    `json:"geonameId"`
	Name        string `json:"name"`
	Region      string `json:"region" doc:"GeoNames admin1 display name; may be empty"`
	CountryCode string `json:"countryCode" doc:"ISO 3166-1 alpha-2 country code"`
	Country     string `json:"country" doc:"English country name"`
}

// FinancialProfile is the per-user financial profile document, distinct from
// the identity profile: city, monthly savings goal, stated annual income,
// and the onboarding stamp.
type FinancialProfile struct {
	City               *ProfileCity `json:"city"`
	MonthlySavingsGoal float64      `json:"monthlySavingsGoal" minimum:"0" maximum:"1e15" doc:"Monthly savings goal in dollars, split across the paychecks dated in each calendar month"`
	StatedAnnualIncome *float64     `json:"statedAnnualIncome" nullable:"true" minimum:"0" maximum:"1e15" doc:"Annual income the user stated, in dollars"`
	OnboardedAt        *string      `json:"onboardedAt" nullable:"true" doc:"RFC3339 UTC instant onboarding finished or was skipped; null until then"`
}

// TransformSchema makes city nullable in the schema: the field marshals as
// null whenever no city is set, and a null city clears it on PUT. Huma
// emits a plain $ref for the pointer field, which would never accept null.
func (FinancialProfile) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	if property, ok := schema.Properties["city"]; ok {
		schema.Properties["city"] = nullableProperty(property)
	}
	return schema
}

// LikelyIncome is the read-only income evidence derived from the stored
// analysis findings. It is income evidence, never planned income.
type LikelyIncome struct {
	AnnualEstimate float64 `json:"annualEstimate" doc:"Annualized estimate in currency units"`
	Currency       string  `json:"currency"`
	Merchant       string  `json:"merchant"`
	Cadence        string  `json:"cadence" doc:"Detected cadence vocabulary from income detection"`
}

// FinancialProfileView is the GET and PUT response for the financial profile.
type FinancialProfileView struct {
	Profile      FinancialProfile `json:"profile"`
	LikelyIncome *LikelyIncome    `json:"likelyIncome"`
	// LikelyIncomeUnavailable is present only when LikelyIncome is null:
	// "no-evidence" when no main consistent inflow with established
	// repetition exists, or "mixed-currencies" when ranking was withheld.
	LikelyIncomeUnavailable string `json:"likelyIncomeUnavailable,omitempty" enum:"no-evidence,mixed-currencies"`
}

// TransformSchema makes likelyIncome nullable in the schema for the same
// reason as the profile city: it marshals as null whenever no main inflow
// is established.
func (FinancialProfileView) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	if property, ok := schema.Properties["likelyIncome"]; ok {
		schema.Properties["likelyIncome"] = nullableProperty(property)
	}
	return schema
}

// CitySearchResult is the response for a city prefix search.
type CitySearchResult struct {
	Cities []ProfileCity `json:"cities"`
}

// ValidateFinancialProfile checks the stored-document rules that do not need
// the city dataset: amounts are finite and nonnegative, and the onboarding
// stamp is null or valid RFC3339. City existence is checked by callers that
// hold the dataset.
func ValidateFinancialProfile(p FinancialProfile) error {
	if math.IsNaN(p.MonthlySavingsGoal) || math.IsInf(p.MonthlySavingsGoal, 0) || p.MonthlySavingsGoal < 0 || p.MonthlySavingsGoal > MaxFinancialProfileMoney {
		return fmt.Errorf("monthly savings goal must be finite, nonnegative, and at most %g", MaxFinancialProfileMoney)
	}
	if p.StatedAnnualIncome != nil {
		v := *p.StatedAnnualIncome
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > MaxFinancialProfileMoney {
			return fmt.Errorf("stated annual income must be finite, nonnegative, and at most %g", MaxFinancialProfileMoney)
		}
	}
	if p.OnboardedAt != nil {
		if _, err := time.Parse(time.RFC3339, *p.OnboardedAt); err != nil {
			return errors.New("onboardedAt must be valid RFC3339 or null")
		}
	}
	if p.City != nil && p.City.GeonameID <= 0 {
		return errors.New("city geonameId must be positive")
	}
	return nil
}
