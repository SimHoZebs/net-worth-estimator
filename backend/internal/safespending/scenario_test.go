package safespending

import (
	"fmt"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// scenario is a test-only fluent builder that reads like a user situation and
// runs production BuildAtCutWithTransactionCategories unchanged. New scenarios
// use non-"checking" account ids by default; production's fallback to an
// account literally named "checking" is pinned by an explicit scenario, never
// relied on accidentally. Amounts reuse fixed/ptr; times reuse stamp;
// assertions reuse assertMoney.
//
//	newScenario(t).
//		at("2026-11-17T12:00:00Z").
//		cash("main", 392).
//		card("visa", 19, 0).
//		paycheck("salary", 7449.65, 30, "main").
//		bill("rent", "2026-11-21", 91.08, "main").
//		cardCharge("visa", "2026-11-10", 100).
//		pendingCardCharge("visa", "2026-11-12", 50).
//		postedPayment("main", "visa", "2026-11-14", 200).
//		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 }).
//		build()
type scenario struct {
	t          *testing.T
	cut        int64
	cutSet     bool
	model      types.FinancialModel
	base       types.SafeSpendingSettings
	categories map[string]types.TransactionCategory

	cashIDs   []string
	cardIDs   []string
	incomeIDs []string
	billIDs   []string

	checkpoints    map[string]*checkpointRequest
	checkpointList []string

	settingsFns []func(*types.SafeSpendingSettings)
}

// checkpointRequest is one account's recorded balance observation. ObservedAt
// zero means "one day before the evidence cut"; hasCheckpoint false records no
// observation at all, which leaves the cash balance missing.
type checkpointRequest struct {
	accountID     string
	balance       float64
	available     *float64
	hasCheckpoint bool
	observedAt    int64
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	return &scenario{
		t:           t,
		categories:  map[string]types.TransactionCategory{},
		checkpoints: map[string]*checkpointRequest{},
	}
}

// at sets the evidence cut. A bare YYYY-MM-DD means the end of that UTC day
// (inclusive); an RFC 3339 timestamp means that exact instant. Matches
// domain.ParseAsOfCut.
func (s *scenario) at(instant string) *scenario {
	s.t.Helper()
	cut, _, err := domain.ParseAsOfCut(instant)
	if err != nil {
		s.t.Fatalf("scenario.at(%q): %v", instant, err)
	}
	s.cut = cut
	s.cutSet = true
	return s
}

// atCut sets the evidence cut to an exact Unix instant (see stamp).
func (s *scenario) atCut(cut int64) *scenario {
	s.cut = cut
	s.cutSet = true
	return s
}

func (s *scenario) requestCheckpoint(req checkpointRequest) {
	if _, seen := s.checkpoints[req.accountID]; !seen {
		s.checkpointList = append(s.checkpointList, req.accountID)
	}
	copy := req
	s.checkpoints[req.accountID] = &copy
}

// cash adds an enabled cash account with a checkpoint at the default observed
// time reporting posted == available == balance.
func (s *scenario) cash(id string, balance float64) *scenario {
	s.model.Accounts = append(s.model.Accounts, types.Account{ID: id, Name: id, Kind: types.AccountKindCash, Enabled: true})
	s.cashIDs = append(s.cashIDs, id)
	available := balance
	s.requestCheckpoint(checkpointRequest{accountID: id, balance: balance, available: &available, hasCheckpoint: true})
	return s
}

// cashPostedOnly adds a cash account whose checkpoint reports no
// bank-available balance; production falls back to the posted balance.
func (s *scenario) cashPostedOnly(id string, posted float64) *scenario {
	s.model.Accounts = append(s.model.Accounts, types.Account{ID: id, Name: id, Kind: types.AccountKindCash, Enabled: true})
	s.cashIDs = append(s.cashIDs, id)
	s.requestCheckpoint(checkpointRequest{accountID: id, balance: posted, available: nil, hasCheckpoint: true})
	return s
}

// cashUnknown adds a cash account with no checkpoint at all; the cash balance
// is missing rather than zero.
func (s *scenario) cashUnknown(id string) *scenario {
	s.model.Accounts = append(s.model.Accounts, types.Account{ID: id, Name: id, Kind: types.AccountKindCash, Enabled: true})
	s.cashIDs = append(s.cashIDs, id)
	s.requestCheckpoint(checkpointRequest{accountID: id, hasCheckpoint: false})
	return s
}

// observedAt pins when an account's checkpoint was observed (see stamp).
func (s *scenario) observedAt(accountID string, observedAt string) *scenario {
	s.t.Helper()
	req, ok := s.checkpoints[accountID]
	if !ok {
		s.t.Fatalf("scenario.observedAt(%q): no checkpoint requested", accountID)
	}
	req.observedAt = stamp(observedAt)
	return s
}

// card adds an enabled credit card closing on closingDay (1..31; 31 means the
// last day of a shorter month; production defaults a missing day to 19). owed
// is the amount currently owed, recorded as a negative card balance checkpoint
// at the default observed time; omit it for a zero balance.
func (s *scenario) card(id string, closingDay int, owed ...float64) *scenario {
	balance := 0.0
	if len(owed) > 0 {
		balance = -owed[0]
	}
	s.model.Accounts = append(s.model.Accounts, types.Account{ID: id, Name: id, Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: closingDay})
	s.cardIDs = append(s.cardIDs, id)
	s.requestCheckpoint(checkpointRequest{accountID: id, balance: balance, hasCheckpoint: true})
	return s
}

// paycheck adds a monthly-by-date income schedule paying amount on monthlyDay
// into a selected cash account, and selects it as income. The schedule starts
// far in the past so every monthly occurrence in the horizon is generated;
// monthly days that do not exist clamp to the last day of shorter months.
func (s *scenario) paycheck(id string, amount float64, monthlyDay int, into string) *scenario {
	if into == "" {
		into = s.firstCash()
	}
	if monthlyDay < 1 {
		monthlyDay = 1
	}
	if monthlyDay > 31 {
		monthlyDay = 31
	}
	s.model.Schedules = append(s.model.Schedules, types.Schedule{
		ID:           id,
		Name:         id,
		Destinations: []string{into},
		Amount:       fixed(amount),
		Recurrence:   types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:    types.IsoDate(fmt.Sprintf("2024-01-%02d", monthlyDay)),
		Enabled:      true,
	})
	s.incomeIDs = append(s.incomeIDs, id)
	return s
}

// bill adds a monthly cash bill (recurring on day, sourced from a selected
// cash account) and selects it. from defaults to the first cash account. A
// bill dated inside the active cycle or payment window is reserved once.
func (s *scenario) bill(id, day string, amount float64, from ...string) *scenario {
	source := s.firstCash()
	if len(from) > 0 {
		source = from[0]
	}
	rule := bill(id, day, amount)
	rule.SourceAccountID = ptr(source)
	s.model.Schedules = append(s.model.Schedules, rule)
	s.billIDs = append(s.billIDs, id)
	return s
}

// billOnce adds a single-occurrence cash bill on day, ending on day.
func (s *scenario) billOnce(id, day string, amount float64, from ...string) *scenario {
	s.bill(id, day, amount, from...)
	last := len(s.model.Schedules) - 1
	s.model.Schedules[last].EndDate = ptr(types.IsoDate(day))
	return s
}

// billUnknownAmount adds a monthly cash bill whose amount cannot be resolved;
// production keeps the row, marks it unknown, and leaves dependent totals
// unknown rather than treating it as zero.
func (s *scenario) billUnknownAmount(id, day string, from ...string) *scenario {
	source := s.firstCash()
	if len(from) > 0 {
		source = from[0]
	}
	s.model.Schedules = append(s.model.Schedules, types.Schedule{
		ID:              id,
		Name:            id,
		SourceAccountID: ptr(source),
		Amount:          types.TransactionAmountResolution{Resolver: "unavailable", Config: map[string]any{}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence:      types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:       types.IsoDate(day),
		Enabled:         true,
	})
	s.billIDs = append(s.billIDs, id)
	return s
}

// schedule adds a raw schedule. It is selected as income when it has no source
// and pays a cash account, otherwise it is selected as a bill; stored ids are
// explicit so nothing relies on production's fallbacks.
func (s *scenario) schedule(rule types.Schedule) *scenario {
	s.model.Schedules = append(s.model.Schedules, rule)
	if rule.SourceAccountID == nil {
		s.incomeIDs = append(s.incomeIDs, rule.ID)
	} else {
		s.billIDs = append(s.billIDs, rule.ID)
	}
	return s
}

// cardCharge records a posted card purchase on day at noon UTC.
func (s *scenario) cardCharge(card, day string, amount float64) *scenario {
	at := eventTime(day, "")
	s.addTransaction(types.Transaction{
		ID:              s.nextTxID("card-charge"),
		Name:            "card charge",
		SourceAccountID: ptr(card),
		Amount:          fixed(amount),
		PostedTime:      at,
		TransactionTime: at,
		Enabled:         true,
		Source:          "banksync",
	})
	return s
}

// pendingCardCharge records a pending (unsettled) card purchase on day at
// noon UTC. A priced pending purchase is forecast as if it will post; it is
// not a posted charge, and a later posted purchase replaces it rather than
// adding a second expense.
func (s *scenario) pendingCardCharge(card, day string, amount float64) *scenario {
	s.addTransaction(types.Transaction{
		ID:              s.nextTxID("pending-card-charge"),
		Name:            "pending card charge",
		SourceAccountID: ptr(card),
		Amount:          fixed(amount),
		TransactionTime: eventTime(day, ""),
		Enabled:         true,
		Pending:         true,
		Source:          "banksync",
	})
	return s
}

// postedPayment records a posted payment on day at noon UTC. from is a cash
// account source, or empty for an external inflow with no source account; to
// is a tracked card for a card payment, a cash account for a transfer, a
// selected cash account for income, or empty for a plain outflow. claim
// optionally claims an exact schedule occurrence. An exact claim uses the
// actual recorded amount and does not deduct a second payment from cash.
func (s *scenario) postedPayment(from, to, day string, amount float64, claim ...*types.TransactionClaim) *scenario {
	tx := types.Transaction{
		ID:              s.nextTxID("payment"),
		Name:            "payment",
		Amount:          fixed(amount),
		PostedTime:      eventTime(day, ""),
		TransactionTime: eventTime(day, ""),
		Enabled:         true,
		Source:          "banksync",
	}
	if from != "" {
		tx.SourceAccountID = ptr(from)
	}
	if to != "" {
		tx.Destinations = []string{to}
	}
	if len(claim) > 0 {
		tx.Claim = claim[0]
	}
	s.addTransaction(tx)
	return s
}

// pendingPayment records a pending payment hold on day at noon UTC. from is
// a cash account source, or empty for an external inflow with no source
// account. Pending counts once like a posted movement for cash; a pending
// claim surfaces pending rather than paid. A pending card repayment is not
// confirmed cash and keeps the conservative statement gate.
func (s *scenario) pendingPayment(from, to, day string, amount float64, claim ...*types.TransactionClaim) *scenario {
	tx := types.Transaction{
		ID:              s.nextTxID("pending-payment"),
		Name:            "pending payment",
		Amount:          fixed(amount),
		TransactionTime: eventTime(day, ""),
		Enabled:         true,
		Pending:         true,
		Source:          "banksync",
	}
	if from != "" {
		tx.SourceAccountID = ptr(from)
	}
	if to != "" {
		tx.Destinations = []string{to}
	}
	if len(claim) > 0 {
		tx.Claim = claim[0]
	}
	s.addTransaction(tx)
	return s
}

// transaction adds a raw recorded transaction.
func (s *scenario) transaction(tx types.Transaction) *scenario {
	s.addTransaction(tx)
	return s
}

func (s *scenario) addTransaction(tx types.Transaction) {
	s.model.Transactions = append(s.model.Transactions, tx)
}

func (s *scenario) nextTxID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, len(s.model.Transactions)+1)
}

// claim builds an exact occurrence claim for a schedule id and occurrence
// date, for use with postedPayment/pendingPayment.
// eventTime resolves an event time: a full RFC 3339 timestamp is used as-is;
// a bare YYYY-MM-DD day uses noon UTC; an empty string uses fallback.
func eventTime(at, fallback string) int64 {
	if at == "" {
		return stamp(fallback)
	}
	if len(at) == len("2006-01-02") {
		return stamp(at + "T12:00:00Z")
	}
	return stamp(at)
}

func claim(scheduleID, occurrenceDate string) *types.TransactionClaim {
	return &types.TransactionClaim{ScheduleID: scheduleID, OccurrenceDate: occurrenceDate}
}

// settings mutates the scenario's SafeSpendingSettings after the builder has
// applied its defaults, so a scenario can clear a selection or set a goal.
// Mutations compose in call order and are applied at build time.
func (s *scenario) settings(mutate func(*types.SafeSpendingSettings)) *scenario {
	s.settingsFns = append(s.settingsFns, mutate)
	return s
}

// stamp parses an RFC 3339 instant. Only test fixtures use it.
func stamp(day string) int64 { v, _ := time.Parse(time.RFC3339, day); return v.Unix() }

func ptr[T any](v T) *T { return &v }

func fixed(v float64) types.TransactionAmountResolution {
	return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": fmt.Sprint(v)}, Inputs: map[string]types.AmountInputBinding{}}
}

// baseModel is one checking account observed on 2026-11-14 with a posted
// balance of 1608.05 and a bank-available balance of 1244.43.
func baseModel() *types.FinancialModel {
	return &types.FinancialModel{Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: "cash", Enabled: true}}, Checkpoints: []types.Checkpoint{{AccountID: "checking", Balance: 1608.05, AvailableBalance: ptr(1244.43), ObservedAt: stamp("2026-11-14T20:00:00Z")}}}
}

func bill(id, day string, amount float64) types.Schedule {
	return types.Schedule{ID: id, Name: id, SourceAccountID: ptr("checking"), Amount: fixed(amount), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: day, Enabled: true}
}

func payment(id string, amount float64, at string) types.Transaction {
	return types.Transaction{ID: id, Name: id, SourceAccountID: ptr("checking"), Amount: fixed(amount), PostedTime: stamp(at), TransactionTime: stamp(at), Enabled: true, Source: "banksync"}
}

func assertMoney(t *testing.T, v *float64, want float64) {
	t.Helper()
	if v == nil {
		t.Fatalf("money = nil, want %.2f", want)
	}
	if *v != want {
		t.Fatalf("money = %.2f, want %.2f", *v, want)
	}
}

// withPayday selects a monthly paycheck into checking so BuildAtCut has a
// known payday even in fixtures about cash or bills. Tests that model their
// own income selection keep it.
func withPayday(m *types.FinancialModel, settings *types.SafeSpendingSettings) *types.SafeSpendingSettings {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if len(settings.IncomeScheduleIDs) > 0 {
		return settings
	}
	const id = "test-payday"
	settings.IncomeScheduleIDs = []string{id}
	for _, rule := range m.Schedules {
		if rule.ID == id {
			return settings
		}
	}
	m.Schedules = append(m.Schedules, types.Schedule{
		ID:           id,
		Name:         id,
		Destinations: []string{"checking"},
		Amount:       fixed(5000),
		Recurrence:   types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:    "2026-01-30",
		Enabled:      true,
	})
	return settings
}

func (s *scenario) firstCash() string {
	if len(s.cashIDs) > 0 {
		return s.cashIDs[0]
	}
	return ""
}

// prepared resolves defaults and returns production inputs. It does not
// mutate anything the caller already read.
func (s *scenario) prepared() (*types.FinancialModel, *types.SafeSpendingSettings, map[string]types.TransactionCategory, int64) {
	s.t.Helper()
	if !s.cutSet {
		s.t.Fatal("scenario.at(...) or scenario.atCut(...) must set the evidence cut before build")
	}
	model := s.model
	// Snapshot checkpoints at build time so cut order does not matter.
	model.Checkpoints = nil
	observedDefault := s.cut - 24*60*60
	for _, id := range s.checkpointList {
		req := s.checkpoints[id]
		if req == nil || !req.hasCheckpoint {
			continue
		}
		observedAt := req.observedAt
		if observedAt == 0 {
			observedAt = observedDefault
		}
		model.Checkpoints = append(model.Checkpoints, types.Checkpoint{
			AccountID:        req.accountID,
			Balance:          req.balance,
			AvailableBalance: req.available,
			ObservedAt:       observedAt,
		})
	}
	settings := s.base
	settings.CashAccountIDs = append([]string{}, s.cashIDs...)
	settings.IncomeScheduleIDs = append([]string{}, s.incomeIDs...)
	settings.BillScheduleIDs = append([]string{}, s.billIDs...)
	settings.CardAccountIDs = append([]string{}, s.cardIDs...)
	for _, mutate := range s.settingsFns {
		mutate(&settings)
	}
	categories := map[string]types.TransactionCategory{}
	for k, v := range s.categories {
		categories[k] = v
	}
	return &model, &settings, categories, s.cut
}

// derivedStatements reuses the scenario inputs to price card statements from
// the same evidence cut, without going through the summary wire fields.
func (s *scenario) derivedStatements() []types.DerivedStatement {
	model, settings, _, cut := s.prepared()
	return deriveStatements(model, settings, cut)
}

// build runs production BuildAtCutWithTransactionCategories over the scenario.
func (s *scenario) build() types.SafeSpendingSummary {
	s.t.Helper()
	model, settings, categories, cut := s.prepared()
	return BuildAtCutWithTransactionCategories(model, settings, cut, categories)
}

// buildAt runs production at an explicit cut without changing the scenario's
// configured cut.
func (s *scenario) buildAt(cut int64) types.SafeSpendingSummary {
	s.t.Helper()
	model, settings, categories, _ := s.prepared()
	return BuildAtCutWithTransactionCategories(model, settings, cut, categories)
}
