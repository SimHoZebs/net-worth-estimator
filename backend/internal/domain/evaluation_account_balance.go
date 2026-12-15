package domain

import (
	"reflect"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Account balance evaluation. It answers whether one named account reached
// its own target, which is a different question from a net worth threshold: a
// household can clear a net worth target while holding no liquid reserve, and
// can hold a full reserve while net worth is negative.

// EvaluateAccountBalanceTimeline finds the first projected date at which the named
// account's own balance reaches target. Rows where the account is absent are
// skipped rather than treated as zero, so a disabled or removed account cannot
// report a spurious first crossing.
func EvaluateAccountBalanceTimeline(timeline *types.EvaluationTimeline, accountID string, target float64) ReachedDatePathResult {
	firstReachedDate := (*string)(nil)
	if timeline == nil {
		return ReachedDatePathResult{Reached: false}
	}
	// Snapshots are built in effective-model account order, so resolve the
	// expected position once and probe it per row (O(R+A)) instead of scanning
	// every row (O(R*A)). Fall back to a scan when shapes diverge.
	accountIndex := -1
	for index, account := range timeline.EffectiveModel.Accounts {
		if account.ID == accountID {
			if account.Display != nil {
				return evaluateDisplayAccountBalanceTimeline(timeline, account.Display, target)
			}
			accountIndex = index
			break
		}
	}
	// Cent comparison, as in the net-worth threshold: the verdict agrees
	// with the displayed (cent-rounded) snapshot balances.
	roundedTarget := roundCurrency(target)
	firstProjectedDate := (*string)(nil)
	for index := range timeline.Rows {
		row := &timeline.Rows[index]
		if row.IsHistorical {
			continue
		}
		date := row.Date
		if firstProjectedDate == nil {
			firstProjectedDate = &date
		}
		var balance float64
		var ok bool
		if accountIndex >= 0 && accountIndex < len(row.AccountSnapshots) &&
			row.AccountSnapshots[accountIndex].AccountID == accountID {
			balance, ok = row.AccountSnapshots[accountIndex].Balance, true
		} else {
			balance, ok = accountBalanceInRow(row, accountID)
		}
		if !ok || roundCurrency(balance) < roundedTarget {
			continue
		}
		reachedDate := row.Date
		firstReachedDate = &reachedDate
		break
	}
	return ReachedDatePathResult{
		AlreadyMet:       firstReachedDate != nil && firstProjectedDate != nil && *firstReachedDate == *firstProjectedDate,
		Reached:          firstReachedDate != nil,
		FirstReachedDate: firstReachedDate,
	}
}

func accountBalanceInRow(row *types.ProjectionRow, accountID string) (float64, bool) {
	for _, snapshot := range row.AccountSnapshots {
		if snapshot.AccountID == accountID {
			return snapshot.Balance, true
		}
	}
	return 0, false
}

var accountBalanceDefinition = func() *Evaluator {
	definition := newReachedDateEvaluator(
		types.EvaluationTypeAccountBalance,
		"Account balance",
		typedConfigParser(ParseAccountBalanceConfig),
		func(ctx *ReaderContext, config any) (PathResult, error) {
			typed := config.(types.AccountBalanceConfig)
			result := EvaluateAccountBalanceTimeline(ctx.GetTimeline(), typed.AccountID, typed.Target)
			return &result, nil
		},
		func(deterministic PathResult) bool {
			return deterministic.(*ReachedDatePathResult).Reached
		},
	)
	definition.ConfigType = reflect.TypeFor[types.AccountBalanceConfig]()
	definition.HasReferences = true
	definition.References = accountBalanceReferences
	definition.RewriteReferences = rewriteAccountBalanceReferences
	definition.DiagnoseConfig = diagnoseAccountBalanceConfig
	return &definition
}()

// diagnoseAccountBalanceConfig warns when the named account is not in the
// model. A missing reference is a runtime warning for every kind, never a
// validation error: configs are stored raw and accounts can be re-added.
func diagnoseAccountBalanceConfig(ctx *ReaderContext, config any) []types.EvaluationDiagnostic {
	typed, ok := config.(types.AccountBalanceConfig)
	if !ok {
		return nil
	}
	timeline := ctx.GetTimeline()
	if timeline == nil {
		return nil
	}
	for _, account := range timeline.EffectiveModel.Accounts {
		if account.ID == typed.AccountID {
			return nil
		}
	}
	return []types.EvaluationDiagnostic{{
		Code:              "account-balance.account.missing",
		Severity:          "warning",
		Message:           "Account '" + typed.AccountID + "' does not exist.",
		RelatedAccountIDs: []string{typed.AccountID},
	}}
}
