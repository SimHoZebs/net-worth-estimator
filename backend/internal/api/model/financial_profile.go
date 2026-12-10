package model

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/cities"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The financial profile is per-user state outside the financial model: it
// survives model import and replacement. Reads and writes run on the scoped
// store like the safe-spending settings; the read-only kill switch blocks
// the PUT through the shared middleware.

type financialProfileOutput struct {
	Body types.FinancialProfileView
}

type financialProfileInput struct {
	Body types.FinancialProfile
}

func (s *handler) getFinancialProfile(_ context.Context, _ *struct{}) (*financialProfileOutput, error) {
	view, err := s.financialProfileView()
	if err != nil {
		return nil, err
	}
	output := &financialProfileOutput{}
	output.Body = view
	return output, nil
}

func (s *handler) setFinancialProfile(_ context.Context, input *financialProfileInput) (*financialProfileOutput, error) {
	profile := input.Body
	if err := validateFinancialProfileInput(profile); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	if profile.City != nil {
		canonical, ok := cities.ByID(profile.City.GeonameID)
		if !ok {
			return nil, huma.Error422UnprocessableEntity("city geonameId does not exist in the city dataset")
		}
		profile.City = &canonical
	}
	if err := s.store.SetFinancialProfile(profile); err != nil {
		return nil, huma.Error500InternalServerError("Cannot save the financial profile")
	}
	view, err := s.financialProfileView()
	if err != nil {
		return nil, err
	}
	output := &financialProfileOutput{}
	output.Body = view
	return output, nil
}

// financialProfileView reads the stored profile (defaults when the user has
// none) beside the likely income derived from the stored analysis findings.
func (s *handler) financialProfileView() (types.FinancialProfileView, error) {
	profile, err := s.store.GetFinancialProfile()
	if err != nil {
		return types.FinancialProfileView{}, huma.Error500InternalServerError("Cannot load the financial profile")
	}
	if profile == nil {
		profile = &types.FinancialProfile{}
	}
	findings, err := s.allAnalysisFindings()
	if err != nil {
		return types.FinancialProfileView{}, huma.Error500InternalServerError("Cannot load income evidence")
	}
	likely, unavailable := likelyIncomeFromFindings(findings)
	view := types.FinancialProfileView{Profile: *profile, LikelyIncome: likely}
	if likely == nil {
		view.LikelyIncomeUnavailable = unavailable
	}
	return view, nil
}

func validateFinancialProfileInput(profile types.FinancialProfile) error {
	return types.ValidateFinancialProfile(profile)
}

// allAnalysisFindings pages through every stored finding for the user. The
// likely income reads the stored latest analysis output only; it never runs
// a new analysis.
func (s *handler) allAnalysisFindings() ([]types.AnalysisFinding, error) {
	findings := []types.AnalysisFinding{}
	cursor := ""
	for {
		page, err := s.store.ListAnalysisFindings(types.AnalysisFindingFilter{Cursor: cursor, Limit: 200})
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return findings, nil
		}
		findings = append(findings, page...)
		cursor = page[len(page)-1].ID
	}
}

type incomeCandidate struct {
	patternID  string
	merchant   string
	cadence    string
	currency   string
	annualized float64
	isMain     bool
}

// likelyIncomeFromFindings derives the likely income from stored income
// findings. The candidate marked income.main-inflow:annualized is the main
// consistent inflow. When no such candidate exists, the unavailable reason
// names why: mixed-currencies when established candidates carry differing
// or missing currencies so ranking was withheld, otherwise no-evidence.
func likelyIncomeFromFindings(findings []types.AnalysisFinding) (*types.LikelyIncome, string) {
	candidates := incomeCandidates(findings)
	established := make([]incomeCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.cadence != "" && candidate.annualized > 0 && !math.IsInf(candidate.annualized, 0) {
			established = append(established, candidate)
		}
	}
	for _, candidate := range established {
		if candidate.isMain {
			return &types.LikelyIncome{
				AnnualEstimate: candidate.annualized,
				Currency:       candidate.currency,
				Merchant:       candidate.merchant,
				Cadence:        candidate.cadence,
			}, ""
		}
	}
	if len(established) > 0 {
		currency := established[0].currency
		mixed := currency == ""
		for _, candidate := range established[1:] {
			if candidate.currency != currency {
				mixed = true
			}
		}
		if mixed {
			return nil, "mixed-currencies"
		}
	}
	return nil, "no-evidence"
}

// incomeCandidates dedupes the per-occurrence income findings into one
// candidate per pattern. The annualized figure is internal ranking input on
// the pattern summary, so the stored value read here is the judgment input's
// pattern estimate; occurrence findings for unpaid patterns carry none.
func incomeCandidates(findings []types.AnalysisFinding) []incomeCandidate {
	seen := map[string]bool{}
	candidates := []incomeCandidate{}
	for _, finding := range findings {
		if finding.Kind != "income" || finding.Status != "active" || finding.Stale || finding.Dismissed {
			continue
		}
		if finding.Review != nil && finding.Review.Decision == "rejected" {
			continue
		}
		isMain, annualizedCode := false, false
		for _, evidence := range finding.Evidence {
			switch evidence.Code {
			case "income.main-inflow:annualized":
				isMain, annualizedCode = true, true
			case "income.inflow:annualized":
				annualizedCode = true
			}
		}
		if !annualizedCode {
			continue
		}
		merchant := finding.Provider
		cadence := finding.Product
		currency := ""
		annualizedText := ""
		patternID := ""
		if finding.Pattern != nil {
			patternID = finding.Pattern.PatternID
			currency = finding.Pattern.Currency
			annualizedText = finding.Pattern.AnnualizedEstimate
		}
		if finding.JudgmentInput != nil {
			if currency == "" {
				currency = finding.JudgmentInput.Pattern.Currency
			}
			if cadence == "" {
				cadence = finding.JudgmentInput.Pattern.Cadence
			}
			if merchant == "" {
				merchant = finding.JudgmentInput.Pattern.Merchant
			}
			if annualizedText == "" {
				annualizedText = finding.JudgmentInput.Pattern.AnnualizedEstimate
			}
			if patternID == "" {
				patternID = finding.JudgmentInput.PatternID
			}
		}
		if patternID == "" {
			patternID = merchant + "\x00" + cadence + "\x00" + currency
		}
		if seen[patternID] {
			continue
		}
		seen[patternID] = true
		annualized, _ := strconv.ParseFloat(strings.TrimSpace(annualizedText), 64)
		candidates = append(candidates, incomeCandidate{
			patternID:  patternID,
			merchant:   merchant,
			cadence:    cadence,
			currency:   currency,
			annualized: annualized,
			isMain:     isMain,
		})
	}
	return candidates
}

type citySearchInput struct {
	Query string `query:"q" doc:"City name prefix, case- and accent-insensitive; fewer than two runes matches nothing"`
	Limit int    `query:"limit" default:"8" doc:"Maximum results; values above 20 are clamped to 20"`
}

type citySearchOutput struct {
	Body types.CitySearchResult
}

func (s *handler) searchCities(_ context.Context, input *citySearchInput) (*citySearchOutput, error) {
	output := &citySearchOutput{}
	output.Body.Cities = cities.Search(input.Query, input.Limit)
	if output.Body.Cities == nil {
		output.Body.Cities = []types.ProfileCity{}
	}
	return output, nil
}
