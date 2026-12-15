// Package safespending owns the evidence-only cash read, separate from projection.
package safespending

import (
	"slices"
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func reason(reasons *[]string, value string) {
	if !slices.Contains(*reasons, value) {
		*reasons = append(*reasons, value)
	}
}

// money rounds one currency amount to cents. The rounding lives in
// evidence.Money so card statements and the summary cannot drift; this alias
// keeps the package's call sites (and the payoff reserve) on the same helper.
func money(value float64) *float64 {
	return evidence.Money(value)
}

// monthlySavingsGoal is the profile's monthly savings goal in dollars. A
// missing or invalid profile goal reads as zero.
func (st *cutState) monthlySavingsGoal() float64 {
	if st.profile == nil {
		return 0
	}
	goal := st.profile.MonthlySavingsGoal
	if goal < 0 || goal != goal || goal > types.MaxFinancialProfileMoney {
		// Unreachable for profiles admitted by profile validation; a caller
		// handing BuildAtCut an unvalidated profile reads as no goal
		// rather than an error.
		return 0
	}
	return goal
}

// cutState carries the evidence assembled during one BuildAtCut pass. The
// helpers below advance it through checkpoint selection, confirmed-fact application,
// baseline derivation and the final availability gate.
type cutState struct {
	s                *types.SafeSpendingSummary
	model            *types.FinancialModel
	settings         *types.SafeSpendingSettings
	profile          *types.FinancialProfile
	latest           map[string]types.Checkpoint
	selected         map[string]bool
	balances         map[string]float64
	transactions     []types.Transaction
	ctx              *amounts
	claims           claimStateResult
	paycheckReceipts paycheckReceipts
	balanceViews     map[int64]cardstatements.RecordedBalance
	cut              int64
	// periodEnd bounds the first ledger period: the day before the second
	// ledger paycheck, or the horizon when the ledger holds one paycheck.
	periodEnd      string
	knownAvailable bool
	// replayed holds per-account cash deltas from recorded movements occurring
	// after the selected checkpoint; pending and posted movements contribute
	// equally, once per movement.
	replayed map[string]float64
	// invalidated marks accounts whose balance cannot be established because a
	// movement touching them has unknown amount or routing. No delta is invented
	// for those accounts.
	invalidated map[string]bool
	// uncovered holds the pending bills' uncovered remainders by bill ID.
	// It is the internal cash-ledger debit for a priced pending claim and
	// never enters the served bill rows.
	uncovered map[string]*float64
	// unknownClosingDay is set when a tracked card carries no statement
	// closing day: nothing can prove which paychecks its obligations fund,
	// so dependent lefts and the cash check stay conservative, never zero.
	unknownClosingDay bool
}

func cashEvidence(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) *cutState {
	day := domain.FormatIsoDate(time.Unix(cut, 0))
	s := types.SafeSpendingSummary{CashAsOf: day, Reasons: []string{}, Bills: []types.SafeSpendingBill{}, Paychecks: []types.SafeSpendingPaycheck{}, ShownPaychecks: []string{}, PlannedPurchases: []types.PlannedPurchaseSummary{}, Cash: types.SafeSpendingCash{DueItems: []types.SafeSpendingDueItem{}}}
	st := &cutState{s: &s, model: model, settings: settings, latest: pickCheckpoints(model, cut), selected: map[string]bool{}, balances: map[string]float64{}, cut: cut, uncovered: map[string]*float64{}}
	st.claims = claimState(model, cut)
	st.applyConfirmedFacts()
	st.paycheckReceipts = st.collectPaycheckReceipts()
	st.deriveBaselines()
	return st
}

// effectiveCashBasis mirrors the owner-facing display choice at this evidence
// cut. A bank-reported available figure is the only thing that can embed
// outgoing holds, so without one posted is the effective figure. Otherwise the
// account's configured basis applies, with available as the default.
func effectiveCashBasis(account types.Account, cp types.Checkpoint) types.DisplayBasis {
	if cp.AvailableBalance == nil || types.NormalizeDisplayBasis(account.DisplayBasis) == types.DisplayBasisPosted {
		return types.DisplayBasisPosted
	}
	return types.DisplayBasisAvailable
}

// pickCheckpoints keeps the newest observation at or before the cut for each
// account. Later checkpoints are not evidence at this instant.
func pickCheckpoints(model *types.FinancialModel, cut int64) map[string]types.Checkpoint {
	latest := map[string]types.Checkpoint{}
	for _, cp := range model.Checkpoints {
		if cp.ObservedAt <= cut {
			old, ok := latest[cp.AccountID]
			if !ok || cp.ObservedAt > old.ObservedAt {
				latest[cp.AccountID] = cp
			}
		}
	}
	return latest
}

// applyConfirmedFacts uses canonical transaction order. Statement balances and
// amount providers use posted replay; spendable cash also includes pending.
func (st *cutState) applyConfirmedFacts() {
	selectedIDs := effectiveAccounts(st.model, st.settings, st.latest)
	for _, id := range selectedIDs {
		st.selected[id] = true
	}
	for id, cp := range st.latest {
		st.balances[id] = cp.Balance
	}
	st.transactions = slices.Clone(st.model.Transactions)
	sort.SliceStable(st.transactions, func(i, j int) bool {
		return domain.CompareTransactionChronology(&st.transactions[i], &st.transactions[j]) < 0
	})
	st.ctx = newAmounts(st.model, st.balances, st.latest)
	st.replayed = map[string]float64{}
	st.invalidated = map[string]bool{}
	invalidate := func(tx types.Transaction, cause string) {
		for _, account := range st.model.Accounts {
			if !evidence.Touches(tx, account.ID) {
				continue
			}
			cp, observed := st.latest[account.ID]
			if domain.SettledParticipates(tx) && (!observed || !coveredByCheckpoint(tx, cp, types.DisplayBasisPosted)) {
				delete(st.balances, account.ID)
			}
			if st.selected[account.ID] && (!observed || !coveredByCheckpoint(tx, cp, effectiveCashBasis(account, cp))) {
				st.invalidated[account.ID] = true
				reason(&st.s.Reasons, cause)
			}
		}
	}
	for _, tx := range st.transactions {
		if !evidence.RecordedByCut(tx, st.cut) {
			continue
		}
		if st.superseded(tx) {
			continue
		}
		if len(tx.Destinations) > 1 {
			invalidate(tx, ReasonPostedRoutingUnknown)
		}
		amount, err := st.ctx.resolveFact(tx)
		if err != nil {
			st.ctx.invalidateRecorded(tx)
			invalidate(tx, ReasonPostedAmountUnavailable)
			continue
		}
		st.ctx.record(tx, amount)
		if len(tx.Destinations) > 1 {
			continue
		}
		for _, account := range st.model.Accounts {
			id := account.ID
			cp, ok := st.latest[id]
			if !ok {
				continue
			}
			delta := evidence.CashDelta(tx, id, amount)
			if delta == 0 {
				continue
			}
			if domain.SettledParticipates(tx) && !coveredByCheckpoint(tx, cp, types.DisplayBasisPosted) {
				if _, known := st.balances[id]; known {
					st.balances[id] += delta
				}
			}
			if st.selected[id] && !coveredByCheckpoint(tx, cp, effectiveCashBasis(account, cp)) {
				st.replayed[id] += delta
			}
		}
	}
}

// Available snapshots use occurred time so a movement keeps its place when it
// settles. Posted snapshots cover only movements already posted at the cut.
func coveredByCheckpoint(tx types.Transaction, cp types.Checkpoint, basis types.DisplayBasis) bool {
	if basis == types.DisplayBasisAvailable {
		return evidence.OccurredInstant(&tx) <= cp.ObservedAt
	}
	return domain.SettledParticipates(tx) && domain.TransactionInstant(&tx) <= cp.ObservedAt
}

// superseded reports whether a claimed row lost to another winning transaction
// for the same exact occurrence; only the winner counts once.
func (st *cutState) superseded(tx types.Transaction) bool {
	// Only a pending claimed row loses to its occurrence winner; callers
	// pass evidence rows, where not settled means pending.
	if domain.SettledParticipates(tx) || tx.Claim == nil {
		return false
	}
	winner := st.claims.byClaim[*tx.Claim]
	return winner != nil && winner.ID != tx.ID
}

// deriveBaselines starts from each selected account's recorded balance and
// accumulates the published cash figure. A selected account without a balance
// observation keeps cash unknown and reports the missing baseline.
func (st *cutState) deriveBaselines() {
	available := 0.0
	st.knownAvailable = len(st.selected) > 0
	if !st.knownAvailable {
		reason(&st.s.Reasons, ReasonCashAccountsMissing)
	}
	for _, a := range st.model.Accounts {
		if !st.selected[a.ID] {
			continue
		}
		cp, ok := st.latest[a.ID]
		if !ok {
			st.knownAvailable = false
			reason(&st.s.Reasons, ReasonCashBaselineMissing)
			continue
		}
		// The bank snapshot is preserved exactly: an effective available
		// figure is the starting cash, otherwise the observed posted
		// total is. Confirmed movements after the checkpoint add on
		// top; nothing is reconstructed from the posted-versus-
		// available gap. Pending and posted movements contribute
		// equally, once per movement.
		snapshot := cp.Balance
		if effectiveCashBasis(a, cp) == types.DisplayBasisAvailable {
			snapshot = *cp.AvailableBalance
		}
		available += snapshot + st.replayed[a.ID]
	}
	// No exactness gate: a clean snapshot plus replayed movements publishes
	// cash, while genuinely unknown amount or routing evidence leaves it
	// unknown rather than inventing a delta.
	publish := st.knownAvailable
	for id, bad := range st.invalidated {
		if bad && st.selected[id] {
			publish = false
		}
	}
	if publish {
		st.s.Cash.Available = evidence.Money(available)
	}
}

func (st *cutState) sortReasons() {
	sort.Strings(st.s.Reasons)
}
