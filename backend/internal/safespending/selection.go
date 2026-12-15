package safespending

import (
	"slices"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// effectiveCardIDs publishes the tracked card set the payoff reserve used,
// in model order.
func effectiveCardIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings) []string {
	ids := []string{}
	for _, card := range cardstatements.Cards(model, settings) {
		ids = append(ids, card.ID)
	}
	return ids
}

// effectiveBillScheduleIDs publishes the bill schedule set the obligations
// used, in model order.
func effectiveBillScheduleIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings, selected map[string]bool) []string {
	ids := []string{}
	for _, rule := range effectiveBills(model.Schedules, selected, settings.BillScheduleIDs) {
		ids = append(ids, rule.ID)
	}
	return ids
}

// candidateBillScheduleIDs publishes every eligible bill schedule id the
// Configure toggles may offer, in model order, regardless of selection.
func candidateBillScheduleIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings, selected map[string]bool) []string {
	ids := []string{}
	for _, rule := range eligibleBills(model.Schedules, selected) {
		ids = append(ids, rule.ID)
	}
	return ids
}

// effectiveIncomeScheduleIDs publishes the income schedule set the payday
// ledger used, in model order.
func effectiveIncomeScheduleIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings, selected map[string]bool) []string {
	ids := []string{}
	for _, rule := range effectiveIncomes(model.Schedules, selected, settings.IncomeScheduleIDs) {
		ids = append(ids, rule.ID)
	}
	return ids
}

// candidateIncomeScheduleIDs publishes every eligible income schedule id the
// Configure toggles may offer, in model order, regardless of selection.
func candidateIncomeScheduleIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings, selected map[string]bool) []string {
	ids := []string{}
	for _, rule := range eligibleIncomes(model.Schedules, selected) {
		ids = append(ids, rule.ID)
	}
	return ids
}

// candidateCardAccountIDs publishes every eligible card account id the
// Configure toggles may offer, in model order, regardless of selection. The
// set comes from cardstatements.CandidateCards, the same owner that computes
// the effective tracked set, so a paid-off card with payment terms stays
// offered and untrackable here exactly as the server tracks it.
func candidateCardAccountIDs(model *types.FinancialModel) []string {
	ids := []string{}
	for _, card := range cardstatements.CandidateCards(model) {
		ids = append(ids, card.ID)
	}
	return ids
}

// candidateCashAccountIDs publishes every eligible cash account id the
// Configure toggles may offer, in model order, regardless of selection. The
// set is the known set effectiveAccounts draws its fallback and explicit
// selections from, so the offered set and the effective set cannot drift.
func candidateCashAccountIDs(model *types.FinancialModel, latest map[string]types.Checkpoint) []string {
	visible, known := cashEligibility(model, latest)
	ids := []string{}
	for _, account := range visible {
		if known[account.ID] {
			ids = append(ids, account.ID)
		}
	}
	return ids
}

// sortedSelected publishes the effective account set in a stable order.
func sortedSelected(selected map[string]bool) []string {
	ids := make([]string, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// eligibleBills is the Configure candidate set: enabled bills sourced from
// a selected cash account with at least one destination outside selected
// cash (or no destination). Selection never changes eligibility.
func eligibleBills(rules []types.Schedule, cash map[string]bool) []types.Schedule {
	all := []types.Schedule{}
	for _, rule := range rules {
		if !rule.Enabled || rule.SourceAccountID == nil || !cash[*rule.SourceAccountID] {
			continue
		}
		if len(rule.Destinations) > 0 && !slices.ContainsFunc(rule.Destinations, func(id string) bool { return !cash[id] }) {
			continue
		}
		all = append(all, rule)
	}
	return all
}

// Configure keeps every eligible bill when the stored selection is automatic.
// An explicit list is authoritative: choosing no bills means no bills, and
// unknown ids select nothing instead of falling back to the full set.
func effectiveBills(rules []types.Schedule, cash map[string]bool, stored []string) []types.Schedule {
	all := eligibleBills(rules, cash)
	if stored == nil {
		return all
	}
	chosen := []types.Schedule{}
	for _, rule := range all {
		if slices.Contains(stored, rule.ID) {
			chosen = append(chosen, rule)
		}
	}
	return chosen
}

// cashEligibility is the one candidate rule for cash accounts: visible drops
// a payment-termed account whose latest observed balance is effectively zero
// (the paid-off display exclusion), and known keeps the non-debt accounts a
// cash selection may draw from. effectiveAccounts and the Configure
// candidates both read it.
func cashEligibility(model *types.FinancialModel, latest map[string]types.Checkpoint) ([]types.Account, map[string]bool) {
	terms := domain.PaymentTermsByAccount(model)
	visible := []types.Account{}
	known := map[string]bool{}
	for _, a := range model.Accounts {
		cp, observed := latest[a.ID]
		if _, termed := terms[a.ID]; termed && observed && cp.Balance > -.005 && cp.Balance < .005 {
			continue
		}
		visible = append(visible, a)
		if a.Kind != types.AccountKindDebt && a.Kind != types.AccountKindCreditCard {
			known[a.ID] = true
		}
	}
	return visible, known
}

// effectiveAccounts preserves Configure's non-debt candidates. A null
// selection falls back to the first enabled cash account, then the first
// cash account. An explicit list is authoritative: choosing no cash account
// means the summary cannot compute cash, and unknown ids select nothing
// instead of falling back.
func effectiveAccounts(model *types.FinancialModel, settings *types.SafeSpendingSettings, latest map[string]types.Checkpoint) []string {
	visible, known := cashEligibility(model, latest)
	selected := []string{}
	seen := map[string]bool{}
	for _, id := range settings.CashAccountIDs {
		if known[id] && !seen[id] {
			selected = append(selected, id)
			seen[id] = true
		}
	}
	if settings.CashAccountIDs != nil {
		return selected
	}
	fallback := ""
	for _, a := range visible {
		if a.Kind == types.AccountKindCash && a.Enabled {
			fallback = a.ID
			break
		}
	}
	if fallback == "" {
		for _, a := range visible {
			if a.Kind == types.AccountKindCash {
				fallback = a.ID
				break
			}
		}
	}
	if known[fallback] {
		selected = append(selected, fallback)
	}
	return selected
}
