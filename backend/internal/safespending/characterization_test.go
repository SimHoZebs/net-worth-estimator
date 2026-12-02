package safespending

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// updateGoldens regenerates testdata/characterization/*.json from current
// production behavior: go test ./internal/safespending -run Characterization -update
var updateGoldens = flag.Bool("update", false, "regenerate golden characterization files")

const characterizationDir = "testdata/characterization"

// characterizationAnchorMonth anchors the per-fixture cut grid. Cuts are
// day-close instants (end of UTC day), independent of TZ.
const characterizationAnchorMonth = "2026-11"

// uiSummarySnapshot is exactly the UI-read slice of SafeSpendingSummary pinned
// by the characterization goldens. Bills carry every JSON field.
type uiSummarySnapshot struct {
	CashAsOf                 string                   `json:"cashAsOf"`
	CycleStart               string                   `json:"cycleStart"`
	CycleEnd                 string                   `json:"cycleEnd"`
	CycleReset               string                   `json:"cycleReset"`
	DaysUntilReset           int                      `json:"daysUntilReset"`
	NextCycleEnd             string                   `json:"nextCycleEnd"`
	CycleFundingPayday       *string                  `json:"cycleFundingPayday"`
	PayoffDate               string                   `json:"payoffDate"`
	PaymentPeriodStart       string                   `json:"paymentPeriodStart"`
	IncomeFunded             *float64                 `json:"incomeFunded"`
	SavingsAllowance         *float64                 `json:"savingsAllowance"`
	FundingRoom              *float64                 `json:"fundingRoom"`
	NextCycleIncome          *float64                 `json:"nextCycleIncome"`
	NextCycleDiscretionary   *float64                 `json:"nextCycleDiscretionary"`
	ForecastCashRoom         *float64                 `json:"forecastCashRoom"`
	CashCushion              *float64                 `json:"cashCushion"`
	PaidByPayday             *float64                 `json:"paidByPayday"`
	UnpaidByPayday           *float64                 `json:"unpaidByPayday"`
	CashAvailable            *float64                 `json:"cashAvailable"`
	EffectiveCashAccountIDs  []string                 `json:"effectiveCashAccountIds"`
	EffectiveCardAccountIDs  []string                 `json:"effectiveCardAccountIds"`
	EffectiveBillScheduleIDs []string                 `json:"effectiveBillScheduleIds"`
	Reasons                  []string                 `json:"reasons"`
	Bills                    []types.SafeSpendingBill `json:"bills"`
}

func snapshotUI(s types.SafeSpendingSummary) uiSummarySnapshot {
	reasons := append([]string{}, s.Reasons...)
	sort.Strings(reasons)
	bills := append([]types.SafeSpendingBill{}, s.Bills...)
	return uiSummarySnapshot{
		CashAsOf:                 s.CashAsOf,
		CycleStart:               s.CycleStart,
		CycleEnd:                 s.CycleEnd,
		CycleReset:               s.CycleReset,
		DaysUntilReset:           s.DaysUntilReset,
		NextCycleEnd:             s.NextCycleEnd,
		CycleFundingPayday:       s.CycleFundingPayday,
		PayoffDate:               s.PayoffDate,
		PaymentPeriodStart:       s.PaymentPeriodStart,
		IncomeFunded:             s.IncomeFunded,
		SavingsAllowance:         s.SavingsAllowance,
		FundingRoom:              s.FundingRoom,
		NextCycleIncome:          s.NextCycleIncome,
		NextCycleDiscretionary:   s.NextCycleDiscretionary,
		ForecastCashRoom:         s.ForecastCashRoom,
		CashCushion:              s.CashCushion,
		PaidByPayday:             s.PaidByPayday,
		UnpaidByPayday:           s.UnpaidByPayday,
		CashAvailable:            s.CashAvailable,
		EffectiveCashAccountIDs:  s.EffectiveCashAccountIDs,
		EffectiveCardAccountIDs:  s.EffectiveCardAccountIDs,
		EffectiveBillScheduleIDs: s.EffectiveBillScheduleIDs,
		Reasons:                  reasons,
		Bills:                    bills,
	}
}

// cutGolden is one cut in a fixture's grid.
type cutGolden struct {
	Name       string                   `json:"name"`
	Date       string                   `json:"date"`
	Cut        int64                    `json:"cut"`
	Summary    uiSummarySnapshot        `json:"summary"`
	Statements []types.DerivedStatement `json:"statements"`
}

// fixtureGolden is one golden file.
type fixtureGolden struct {
	Fixture string      `json:"fixture"`
	Cuts    []cutGolden `json:"cuts"`
}

// characterizationFixture is a reusable named model.
type characterizationFixture struct {
	name       string
	model      *types.FinancialModel
	settings   *types.SafeSpendingSettings
	categories map[string]types.TransactionCategory
	cycleDay   int
	closingDay int
	payoffDay  int
}

func namedCut(t *testing.T, name, date string) namedCutValue {
	t.Helper()
	return namedCutValue{name: name, date: date, cut: mustDayClose(t, date)}
}

type namedCutValue struct {
	name string
	date string
	cut  int64
}

func monthDay(month string, day int) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		panic(err)
	}
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day < 1 {
		day = 1
	}
	if day > last {
		day = last
	}
	return fmt.Sprintf("%s-%02d", month, day)
}

func cutGrid(t *testing.T, cycleDay, closingDay, payoffDay int) []namedCutValue {
	t.Helper()
	resetDate := monthDay(characterizationAnchorMonth, cycleDay)
	closeDate := monthDay(characterizationAnchorMonth, closingDay)
	payoffDate := monthDay(characterizationAnchorMonth, payoffDay)
	midCycle := domain.FormatIsoDate(domain.MustParseIsoDate(resetDate).AddDate(0, 0, 8))
	return []namedCutValue{
		namedCut(t, "day-before-reset", previousIsoDay(resetDate)),
		namedCut(t, "reset-day", resetDate),
		namedCut(t, "mid-cycle", midCycle),
		namedCut(t, "day-before-card-close", previousIsoDay(closeDate)),
		namedCut(t, "close-day", closeDate),
		namedCut(t, "day-after-close", nextIsoDay(closeDate)),
		namedCut(t, "payoff-day", payoffDate),
		namedCut(t, "day-after-payoff", nextIsoDay(payoffDate)),
		// Month-end clamp dates: day-31 in a 31-day month, month end in
		// February in a non-leap year (2027) and a leap year (2028).
		namedCut(t, "month-end-jan-31", "2027-01-31"),
		namedCut(t, "month-end-feb-28", "2027-02-28"),
		namedCut(t, "month-end-feb-29", "2028-02-29"),
	}
}

func characterizationFixtures(t *testing.T) []characterizationFixture {
	t.Helper()
	fixtures := []characterizationFixture{}

	add := func(name string, model *types.FinancialModel, settings *types.SafeSpendingSettings, categories map[string]types.TransactionCategory) {
		fixtures = append(fixtures, makeFixture(name, model, settings, categories))
	}

	// Reusable existing fixtures, exactly as production tests construct them.
	pm, ps := paydayFixture(t)
	add("paydayFixture", pm, ps, nil)

	nm, ns := novemberForecastFixture(t)
	add("novemberForecastFixture", nm, ns, nil)

	em, es, etx := embeddedIncomeFixture()
	add("embeddedIncomeFixture", em, es, embeddedIncomeCategories(etx))

	// baseModel variants.
	bm := baseModel()
	add("baseModel", bm, nil, nil)

	noAvail := baseModel()
	noAvail.Checkpoints[0].AvailableBalance = nil
	add("baseModel-no-available-balance", noAvail, nil, nil)

	noCp := baseModel()
	noCp.Checkpoints = nil
	add("baseModel-no-checkpoint", noCp, nil, nil)

	scheduled := baseModel()
	scheduled.Schedules = []types.Schedule{
		bill("rent", "2026-11-15", 1200),
		{ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(4000), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true},
	}
	add("baseModel-scheduled", scheduled, &types.SafeSpendingSettings{IncomeScheduleIDs: []string{"salary"}}, nil)

	// New scenarios built with the scenario builder use non-"checking" ids.
	addScenario := func(name string, s *scenario) {
		model, settings, categories, _ := s.prepared()
		add(name, model, settings, categories)
	}

	addScenario("scenario-simple-cash", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 500))

	addScenario("scenario-paycheck-and-bill", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 392).
		paycheck("salary", 7449.65, 30, "main").
		bill("rent", "2026-11-21", 91.08, "main"))

	addScenario("scenario-one-card", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 1000).
		card("visa", 19, 250).
		paycheck("salary", 4000, 30, "main"))

	addScenario("scenario-card-activity", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 1000).
		card("visa", 19, 100).
		cardCharge("visa", "2026-11-10", 60).
		pendingCardCharge("visa", "2026-11-12", 40).
		postedPayment("main", "visa", "2026-11-14", 50))

	addScenario("scenario-two-cards-different-close", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 2000).
		card("visa", 5, 100).
		card("amex", 25, 200).
		paycheck("salary", 4000, 30, "main"))

	addScenario("scenario-negative-cushion", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", -100).
		paycheck("salary", 4000, 30, "main"))

	addScenario("scenario-pending-claims", newScenario(t).
		at("2026-11-17T12:00:00Z").
		cash("main", 1500).
		card("visa", 19, 500).
		pendingPayment("main", "visa", "2026-11-16", 100))

	// Regression fixtures for the Phase 4 statement-package move. Each
	// isolates one derivation behavior so an old-vs-new golden comparison
	// pinpoints it: (a) a pending card charge with an unpriced hold and a
	// Claim to an enabled schedule, both inside the open statement and
	// beyond the ledger horizon; (b) an explicit card selection covering a
	// strict subset of enabled cards with an intercard movement touching the
	// unselected card; (c) a scheduled card-autopay bill (cash to card) due
	// inside the open-estimate horizon.
	{
		// (a1) Unpriced hold + exact claim, dated inside the open statement.
		// The claimed schedule occurrence prices the estimate.
		m := baseModel()
		m.Accounts = append(m.Accounts, types.Account{ID: "card-a", Name: "Card A", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19})
		m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "card-a", Balance: -500, ObservedAt: mustDayClose(t, "2026-10-19")})
		sched := bill("charge-schedule", "2026-11-12", 50)
		sched.SourceAccountID = ptr("card-a")
		m.Schedules = []types.Schedule{sched}
		hold := unpriced(pricedPendingCharge("pending-claimed-charge", 35, "2026-11-14T12:00:00Z"))
		hold.Claim = &types.TransactionClaim{ScheduleID: "charge-schedule", OccurrenceDate: "2026-11-12"}
		m.Transactions = []types.Transaction{hold}
		add("regression-pending-claim-in-range", m, nil, nil)
	}
	{
		// (a2) Same shape dated beyond the ledger horizon (card closes on
		// the 30th, cut on the close day, hold posted that noon): the priced
		// authorization reserves once as outside-horizon carry.
		m, _ := paydayFixture(t)
		m.Accounts[1].StatementClosingDay = 30
		m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: mustDayClose(t, "2026-11-19")})
		sched := bill("claim-schedule", "2026-11-30", 35)
		sched.SourceAccountID = ptr("card-a")
		m.Schedules = append(m.Schedules, sched)
		hold := unpriced(pricedPendingCharge("pending-claim-beyond", 35, "2026-11-30T12:00:00Z"))
		hold.Claim = &types.TransactionClaim{ScheduleID: "claim-schedule", OccurrenceDate: "2026-11-30"}
		m.Transactions = append(m.Transactions, hold)
		add("regression-pending-claim-beyond-horizon", m, &types.SafeSpendingSettings{
			CardAccountIDs:    []string{"card-a", "card-b"},
			CashAccountIDs:    []string{"checking"},
			IncomeScheduleIDs: []string{"salary"},
			BillScheduleIDs:   []string{"rent"},
		}, nil)
	}
	{
		// (b) Explicit selection of a strict subset of enabled cards with an
		// intercard movement touching the unselected card.
		m, _ := paydayFixture(t)
		transferAt := stamp("2026-11-10T10:00:00Z")
		m.Transactions = []types.Transaction{{
			ID: "transfer", Name: "transfer", SourceAccountID: ptr("card-a"),
			Destinations: []string{"card-b"}, Amount: fixed(50),
			TransactionTime: transferAt, PostedTime: transferAt,
			Enabled: true, Source: "user",
		}}
		add("regression-subset-selection-intercard", m, &types.SafeSpendingSettings{
			CardAccountIDs:    []string{"card-a"},
			CashAccountIDs:    []string{"checking"},
			IncomeScheduleIDs: []string{"salary"},
			BillScheduleIDs:   []string{"rent"},
		}, nil)
	}
	{
		// (c) Scheduled card-autopay bill (cash to card) due inside the
		// open-estimate horizon.
		m := baseModel()
		m.Accounts = append(m.Accounts, types.Account{ID: "card-a", Name: "Card A", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19})
		m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "card-a", Balance: -100, ObservedAt: mustDayClose(t, "2026-10-19")})
		purchase := payment("new-charge", 80, "2026-11-10T10:00:00Z")
		purchase.SourceAccountID = ptr("card-a")
		purchase.Destinations = nil
		m.Transactions = []types.Transaction{purchase}
		autopay := bill("card-payment", "2026-11-30", 150)
		autopay.Destinations = []string{"card-a"}
		m.Schedules = append(m.Schedules, autopay)
		add("regression-scheduled-card-autopay", m, &types.SafeSpendingSettings{
			BillScheduleIDs: []string{"card-payment"},
		}, nil)
	}

	return fixtures
}

func makeFixture(name string, model *types.FinancialModel, settings *types.SafeSpendingSettings, categories map[string]types.TransactionCategory) characterizationFixture {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if categories == nil {
		categories = map[string]types.TransactionCategory{}
	}
	cycleDay := calendarDay(settings.CycleStartDay, types.DefaultSafeSpendingCycleStartDay)
	payoffDay := calendarDay(settings.CardPayoffDay, types.DefaultSafeSpendingPaydayDay)
	closingDay := cardstatements.DefaultClosingDay
	for _, a := range model.Accounts {
		if a.Enabled && a.Kind == types.AccountKindCreditCard {
			closingDay = cardstatements.ClosingDay(a)
			break
		}
	}
	return characterizationFixture{name: name, model: model, settings: settings, categories: categories, cycleDay: cycleDay, closingDay: closingDay, payoffDay: payoffDay}
}

func TestCharacterizationGolden(t *testing.T) {
	for _, fixture := range characterizationFixtures(t) {
		t.Run(fixture.name, func(t *testing.T) {
			golden := buildFixtureGolden(t, fixture)
			got, err := json.MarshalIndent(golden, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			path := filepath.Join(characterizationDir, fixture.name+".json")
			if *updateGoldens {
				if err := os.MkdirAll(characterizationDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden %s: %v (regenerate with -update)", path, err)
			}
			if string(want) != string(got) {
				t.Fatalf("characterization golden mismatch for %s\n%s\nregenerate with: go test ./internal/safespending -run TestCharacterizationGolden -update", fixture.name, renderDiff(string(want), string(got)))
			}
		})
	}
}

func buildFixtureGolden(t *testing.T, fixture characterizationFixture) fixtureGolden {
	cuts := []cutGolden{}
	for _, cut := range cutGrid(t, fixture.cycleDay, fixture.closingDay, fixture.payoffDay) {
		summary := BuildAtCutWithTransactionCategories(fixture.model, fixture.settings, cut.cut, fixture.categories)
		statements := deriveStatements(fixture.model, fixture.settings, cut.cut)
		if statements == nil {
			statements = []types.DerivedStatement{}
		}
		cuts = append(cuts, cutGolden{Name: cut.name, Date: cut.date, Cut: cut.cut, Summary: snapshotUI(summary), Statements: statements})
	}
	return fixtureGolden{Fixture: fixture.name, Cuts: cuts}
}

// renderDiff prints a readable line-oriented diff between golden and current.
func renderDiff(want, got string) string {
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	var b strings.Builder
	max := len(wantLines)
	if len(gotLines) > max {
		max = len(gotLines)
	}
	shown := 0
	for i := 0; i < max; i++ {
		var w, g string
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if w == g {
			continue
		}
		fmt.Fprintf(&b, "line %d:\n  golden: %s\n  actual: %s\n", i+1, w, g)
		shown++
		if shown >= 40 {
			fmt.Fprintf(&b, "... (%d more differing lines truncated)\n", max-i-1)
			break
		}
	}
	if shown == 0 {
		return "(only trailing whitespace differs)"
	}
	return b.String()
}
