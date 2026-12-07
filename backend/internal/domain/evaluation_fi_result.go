package domain

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Pure FI result builders: withdrawal summaries over
// branch-simulation outcomes. Go is the owner of these builders.

func constraintAccountIDs(constraint accountTransactionConstraint) []string {
	switch constraint.Type {
	case "source-unavailable", "source-floor":
		return []string{constraint.AccountID}
	case "destination-ceiling":
		return constraint.AccountIDs
	default:
		return []string{}
	}
}

// transactionUnfulfilled is the per-attempt shortfall under the shared
// rounded-parts rule, so FI shortfall classification (periods, first
// shortfall) can never disagree with the emitted cent amounts.
func transactionUnfulfilled(requested, realized float64) float64 {
	return roundedPartsShortfall(requested, realized)
}

func summarizeWithdrawals(attempts []withdrawalAttempt) *FIWithdrawalSummary {
	requestedAmount := 0.0
	realizedAmount := 0.0
	for _, attempt := range attempts {
		requestedAmount += attempt.requestedAmount
		realizedAmount += attempt.realizedAmount
	}
	requestedRounded := roundCents(requestedAmount)
	realizedRounded := roundCents(realizedAmount)
	shortfallAmount := 0.0
	if requestedRounded-realizedRounded > fiEpsilon {
		shortfallAmount = roundCents(requestedRounded - realizedRounded)
	}
	shortfallPeriods := map[IsoDate][]withdrawalAttempt{}
	for _, attempt := range attempts {
		if transactionUnfulfilled(attempt.requestedAmount, attempt.realizedAmount) <= fiEpsilon {
			continue
		}
		shortfallPeriods[attempt.date] = append(shortfallPeriods[attempt.date], attempt)
	}
	dates := make([]IsoDate, 0, len(shortfallPeriods))
	for date := range shortfallPeriods {
		dates = append(dates, date)
	}
	sort.Slice(dates, func(i, j int) bool { return CompareIsoDates(dates[i], dates[j]) < 0 })

	var firstShortfallDate *IsoDate
	if len(dates) > 0 {
		first := dates[0]
		firstShortfallDate = &first
	}

	var firstAttempts []withdrawalAttempt
	if len(dates) > 0 {
		for _, attempt := range attempts {
			if attempt.date == dates[0] {
				firstAttempts = append(firstAttempts, attempt)
			}
		}
	}
	firstRequested := 0.0
	firstRealized := 0.0
	for _, attempt := range firstAttempts {
		firstRequested += attempt.requestedAmount
		firstRealized += attempt.realizedAmount
	}
	firstRequested = roundCents(firstRequested)
	firstRealized = roundCents(firstRealized)

	var firstShortfall *types.FIFirstShortfall
	if len(firstAttempts) > 0 {
		firstShortfallAmount := 0.0
		if firstRequested-firstRealized > fiEpsilon {
			firstShortfallAmount = roundCents(firstRequested - firstRealized)
		}
		constraintTypes := []string{}
		seenTypes := map[string]bool{}
		relatedFirst := []string{}
		for _, attempt := range firstAttempts {
			for _, constraint := range attempt.bindingConstraints {
				if !seenTypes[constraint.Type] {
					seenTypes[constraint.Type] = true
					constraintTypes = append(constraintTypes, constraint.Type)
				}
				relatedFirst = append(relatedFirst, constraintAccountIDs(constraint)...)
			}
			if attempt.accountID != nil {
				relatedFirst = append(relatedFirst, *attempt.accountID)
			}
		}
		firstShortfall = &types.FIFirstShortfall{
			Date:              dates[0],
			RequestedAmount:   firstRequested,
			RealizedAmount:    firstRealized,
			ShortfallAmount:   firstShortfallAmount,
			Constraints:       uniqueSortedStrings(constraintTypes),
			RelatedAccountIDs: uniqueSortedStrings(relatedFirst),
		}
	}

	return &FIWithdrawalSummary{
		RequestedAmount:    requestedRounded,
		RealizedAmount:     realizedRounded,
		ShortfallAmount:    shortfallAmount,
		FirstShortfallDate: firstShortfallDate,
		FirstShortfall:     firstShortfall,
	}
}

// SelectFIOutcomeIndex picks the detailed-rerun candidate.
func SelectFIOutcomeIndex(outcomes []*FIRunOutcome) int {
	successfulIndex := -1
	for index, outcome := range outcomes {
		if outcome.CycleEstablished {
			successfulIndex = index
			break
		}
	}
	if successfulIndex >= 0 {
		return successfulIndex
	}
	for index := len(outcomes) - 1; index >= 0; index-- {
		if outcomes[index].Status != "ineligible" {
			return index
		}
	}
	return len(outcomes) - 1
}
