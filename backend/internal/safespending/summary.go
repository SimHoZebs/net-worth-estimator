// Package safespending owns the evidence-only cash read, separate from projection.
package safespending

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func money(value float64) *float64 {
	value = math.Round(value*100) / 100
	return &value
}

func reason(reasons *[]string, value string) {
	if !slices.Contains(*reasons, value) {
		*reasons = append(*reasons, value)
	}
}

func fact(t types.Transaction) bool {
	// Pending is bank evidence even when simulation intentionally disables it.
	return (t.Enabled || t.Pending) && !t.Void && t.Source != "projected"
}

func posted(t types.Transaction, cut int64) bool {
	return fact(t) && !t.Pending && t.PostedTime > 0 && t.PostedTime <= cut && domain.TransactionInstant(&t) <= cut
}

// recordedByCut reports whether a movement is evidence at the cut. Pending
// authorizations and posted settlements are equivalent here: a stored pending
// row counts once it has occurred, a bank row counts once it is also posted
// (posted time at or before the cut), void rows, projected rows, and facts
// dated after the cut never do. The stored Pending flag itself is unchanged.
// Unscheduled spending needs no claim, so it shares this predicate with, but
// does not require, the claim-based helper.
func recordedByCut(t types.Transaction, cut int64) bool {
	return posted(t, cut) || (fact(t) && t.Pending && occurredInstant(&t) <= cut)
}

// occurredInstant is the stable occurred time of a movement. Unlike
// domain.TransactionInstant it does not shift a posted bank row to its posted
// time, so checkpoint coverage cannot move one movement across a checkpoint
// between its occurred and posted timestamps. Canonical chronology
// (domain.TransactionInstant, domain.CompareTransactionChronology) stays
// untouched for ordering and replay.
func occurredInstant(t *types.Transaction) int64 {
	if t.TransactionTime > 0 {
		return t.TransactionTime
	}
	return t.PostedTime
}

// cutState carries the evidence assembled during one BuildAtCut pass. The
// helpers below advance it through checkpoint selection, confirmed-fact application,
// baseline derivation and the final availability gate.
type cutState struct {
	s              *types.SafeSpendingSummary
	model          *types.FinancialModel
	settings       *types.SafeSpendingSettings
	latest         map[string]types.Checkpoint
	selected       map[string]bool
	balances       map[string]float64
	transactions   []types.Transaction
	ctx            *amounts
	claims         claimStateResult
	categories     map[string]types.TransactionCategory
	reconciliation incomeReconciliation
	balanceViews   map[int64]recordedBalanceView
	cycleStart     string
	cut            int64
	knownAvailable bool
	// replayed holds per-account cash deltas from recorded movements occurring
	// after the selected checkpoint; pending and posted movements contribute
	// equally, once per movement.
	replayed map[string]float64
	// invalidated marks accounts whose balance cannot be established because a
	// movement touching them has unknown amount or routing. No delta is invented
	// for those accounts.
	invalidated map[string]bool
}

// recordedBalanceView is the read-only slice of one evidence cut needed to
// price a statement close. Statement derivation asks for the same close cut
// more than once (a closed row is priced and then re-read as a reserve), so the
// slice is cached per instant inside one build instead of replaying the same
// posted history for every request.
type recordedBalanceView struct {
	latest   map[string]types.Checkpoint
	balances map[string]float64
}

func (st *cutState) recordedBalanceAt(cut int64) recordedBalanceView {
	if st.balanceViews == nil {
		st.balanceViews = map[int64]recordedBalanceView{}
	}
	if view, ok := st.balanceViews[cut]; ok {
		return view
	}
	evidence := cashEvidence(st.model, st.settings, cut)
	view := recordedBalanceView{latest: evidence.latest, balances: evidence.balances}
	st.balanceViews[cut] = view
	return view
}

func cashEvidence(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) *cutState {
	return cashEvidenceWithCategories(model, settings, cut, nil)
}

func cashEvidenceWithCategories(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64, categories map[string]types.TransactionCategory) *cutState {
	day := domain.FormatIsoDate(time.Unix(cut, 0))
	s := types.SafeSpendingSummary{CashAsOf: day, Status: "available", Reasons: []string{}, Baselines: []types.SafeSpendingBaseline{}, Bills: []types.SafeSpendingBill{}, Statements: []types.SafeSpendingStatement{}}
	st := &cutState{s: &s, model: model, settings: settings, latest: pickCheckpoints(model, cut), selected: map[string]bool{}, balances: map[string]float64{}, categories: categories, cut: cut}
	st.cycleStart = st.incomeCycleStart()
	st.claims = claimState(model, cut)
	st.applyConfirmedFacts()
	st.reconciliation = st.reconcileIncome()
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
			if !touches(tx, account.ID) {
				continue
			}
			cp, observed := st.latest[account.ID]
			if !tx.Pending && (!observed || !coveredByCheckpoint(tx, cp, types.DisplayBasisPosted)) {
				delete(st.balances, account.ID)
			}
			if st.selected[account.ID] && (!observed || !coveredByCheckpoint(tx, cp, effectiveCashBasis(account, cp))) {
				st.invalidated[account.ID] = true
				reason(&st.s.Reasons, cause)
			}
		}
	}
	for _, tx := range st.transactions {
		if !recordedByCut(tx, st.cut) {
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
			delta := cashDelta(tx, id, amount)
			if delta == 0 {
				continue
			}
			if !tx.Pending && !coveredByCheckpoint(tx, cp, types.DisplayBasisPosted) {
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
		return occurredInstant(&tx) <= cp.ObservedAt
	}
	return !tx.Pending && domain.TransactionInstant(&tx) <= cp.ObservedAt
}

// superseded reports whether a claimed row lost to another winning transaction
// for the same exact occurrence; only the winner counts once.
func (st *cutState) superseded(tx types.Transaction) bool {
	if !tx.Pending || tx.Claim == nil {
		return false
	}
	winner := st.claims.byClaim[*tx.Claim]
	return winner != nil && winner.ID != tx.ID
}

// deriveBaselines starts from each selected account's recorded balance.
func (st *cutState) deriveBaselines() {
	available := 0.0
	for _, a := range st.model.Accounts {
		if !st.selected[a.ID] {
			continue
		}
		b := types.SafeSpendingBaseline{AccountID: a.ID, AccountName: a.Name, Basis: "missing", Status: "missing", Reasons: []string{}}
		cp, ok := st.latest[a.ID]
		if !ok {
			reason(&b.Reasons, ReasonCashBaselineMissing)
		} else {
			b.ObservedAt = &cp.ObservedAt
			b.PostedBalance = &cp.Balance
			b.AvailableBalance = cp.AvailableBalance
			basis := effectiveCashBasis(a, cp)
			b.Basis = string(basis)
			b.Status = "available"
			// The bank snapshot is preserved exactly: an effective available
			// figure is the starting cash, otherwise the observed posted
			// total is. Confirmed movements after the checkpoint add on
			// top; nothing is reconstructed from the posted-versus-
			// available gap. Pending and posted movements contribute
			// equally, once per movement.
			snapshot := cp.Balance
			if basis == types.DisplayBasisAvailable {
				snapshot = *cp.AvailableBalance
			}
			accountCash := snapshot + st.replayed[a.ID]
			available += accountCash
		}
		for _, r := range b.Reasons {
			reason(&st.s.Reasons, r)
		}
		st.s.Baselines = append(st.s.Baselines, b)
	}
	if len(st.selected) == 0 {
		reason(&st.s.Reasons, ReasonCashAccountsMissing)
	}
	st.knownAvailable = len(st.selected) > 0
	for _, b := range st.s.Baselines {
		if b.Basis == "missing" {
			st.knownAvailable = false
		}
	}
	// No exactness gate: a clean snapshot plus replayed movements publishes
	// cash, while genuinely unknown amount or routing evidence leaves it
	// unknown rather than inventing a delta. Status follows reasons, so an
	// unknown movement is uncertain rather than a missing baseline.
	publish := st.knownAvailable
	for id, bad := range st.invalidated {
		if bad && st.selected[id] {
			publish = false
		}
	}
	if publish {
		st.s.CheckingAvailable = money(available)
	}
}

func (st *cutState) gateStatus() {
	if len(st.s.Reasons) > 0 {
		st.s.Status = "uncertain"
	}
	if !st.knownAvailable {
		st.s.Status = "missing"
	}
	sort.Strings(st.s.Reasons)
}

func touches(tx types.Transaction, id string) bool {
	return (tx.SourceAccountID != nil && *tx.SourceAccountID == id) || slices.Contains(tx.Destinations, id)
}

// cashDelta is used only for a single destination. Multi-destination recorded
// rows have no stored allocation evidence and are reported as uncertain above.
func cashDelta(tx types.Transaction, id string, amount float64) float64 {
	delta := 0.0
	if tx.SourceAccountID != nil && *tx.SourceAccountID == id {
		delta -= amount
	}
	for _, dest := range tx.Destinations {
		if dest == id {
			delta += amount
		}
	}
	return delta
}
