package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// BuildAtCut produces the near-term cash read from one evidence cut. It keeps
// recorded cash, selected-account baselines, dated obligations, statement
// evidence and the status/reasons those facts support. Income forecasts,
// spending-cycle boundaries and payment-pace totals are deliberately absent:
// the cash read never assumes a future deposit or a future payoff date.
//
// Every field that depended on those assumptions stays in the JSON shape but
// is omitted (nil or zero) by this build. See types.SafeSpendingSummary.
func BuildAtCut(model *types.FinancialModel, settings *types.SafeSpendingSettings, factualCut int64) types.SafeSpendingSummary {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	st := cashEvidence(model, settings, factualCut)
	today := st.s.CashAsOf
	end := nearTermBillEnd(today)
	total := buildObligations(st.s, model, settings, st.selected, st.ctx, st.claims, today, end)
	flagPossibleHoldOverlap(st, end)
	st.s.Statements = statementEvidence(model, settings, factualCut)
	st.gateStatus()
	// SafeToSpend is recorded cash less the near-term commitments the evidence
	// can price. An unpriced commitment leaves it unknown; a known shortfall
	// leaves no room rather than a negative allowance.
	if total != nil && st.s.CheckingAvailable != nil {
		st.s.SafeToSpend = money(max(0, *st.s.CheckingAvailable-*total))
	}
	return *st.s
}

// statementEvidence maps the shared statement derivation into the summary's
// evidence rows. Unknown derived rows keep a null amount and the estimated
// kind so the published enum stays closed or estimated.
func statementEvidence(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) []types.SafeSpendingStatement {
	names := map[string]string{}
	for _, account := range model.Accounts {
		names[account.ID] = account.Name
	}
	selected := map[string]bool{}
	for _, card := range effectiveCards(model, settings) {
		selected[card.ID] = true
	}
	rows := []types.SafeSpendingStatement{}
	for _, derived := range DeriveStatements(model, settings, cut) {
		if !selected[derived.AccountID] {
			continue
		}
		kind := derived.Kind
		if kind == "unknown" {
			kind = "estimated"
		}
		rows = append(rows, types.SafeSpendingStatement{
			AccountID:   derived.AccountID,
			Name:        names[derived.AccountID],
			ClosingDate: derived.ClosingDate,
			Kind:        kind,
			Amount:      derived.Balance,
		})
	}
	return rows
}
