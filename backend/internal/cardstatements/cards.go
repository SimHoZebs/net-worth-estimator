package cardstatements

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// CandidateCards is every enabled declared credit card, in model order: the
// set the Configure toggles may offer, regardless of selection. It owns the
// eligibility rule the payoff reserve's automatic set uses, so the offered
// set and the automatic set cannot drift.
func CandidateCards(model *types.FinancialModel) []types.Account {
	cards := []types.Account{}
	for _, account := range model.Accounts {
		if account.Enabled && account.Kind == types.AccountKindCreditCard {
			cards = append(cards, account)
		}
	}
	return cards
}

// Cards mirrors the frontend's declared-credit-card selection for the payoff
// reserve path. A null selection falls back to CandidateCards. An explicit
// selection is authoritative but still limited to declared credit cards, so
// a neutral synced cash account or an unrelated loan is never tracked as a
// card and a declared card is never silently dropped. DeriveStatements
// instead prices every enabled credit card and ignores the selection; only
// the reserve uses Cards.
func Cards(model *types.FinancialModel, settings *types.SafeSpendingSettings) []types.Account {
	cards := CandidateCards(model)
	if settings.CardAccountIDs == nil {
		return cards
	}
	chosen := []types.Account{}
	for _, account := range cards {
		for _, id := range settings.CardAccountIDs {
			if account.ID == id {
				chosen = append(chosen, account)
				break
			}
		}
	}
	return chosen
}

// TrackedCards indexes the cards a movement must connect on both ends to be an
// internal transfer rather than cash settling a purchase.
func TrackedCards(cards []types.Account) map[string]bool {
	tracked := map[string]bool{}
	for _, card := range cards {
		tracked[card.ID] = true
	}
	return tracked
}
