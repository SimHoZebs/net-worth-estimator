package domain

import (
	"encoding/json"
	"sort"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// assertCentExact fails unless v is exactly representable in cents under the
// shared money rule.
func assertCentExact(t *testing.T, label string, v float64) {
	t.Helper()
	if _, ok := money.Cents(v); !ok || money.Round(v) != v {
		t.Fatalf("%s = %v is not cent-exact", label, v)
	}
}

// TestRenderProjectionResultCentsExact pins the wire boundary: rows, events,
// summaries, and totals are cent-rounded, totals sum the rounded wire rows,
// and internal rows/events are never mutated by rendering.
func TestRenderProjectionResultCentsExact(t *testing.T) {
	source := "checking"
	account := types.Account{ID: source, Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay(source, "Checking")}
	other := "savings"
	account2 := types.Account{ID: other, Name: "Savings", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay(other, "Savings")}
	model := types.FinancialModel{
		Accounts: []types.Account{account, account2},
		Transactions: []types.Transaction{
			{ID: "bill", Name: "Bill", SourceAccountID: &source, Enabled: true},
		},
	}
	internalEvent := types.TransactionEvent{
		Date: "2026-02-05", Sequence: 1,
		Origin:          types.TransactionOrigin{TransactionID: "bill"},
		RequestedAmount: 10.005, RealizedAmount: 3.335,
		AccountDeltas:  []types.TransactionAccountDelta{{AccountID: source, Delta: -3.335}},
		BalancesBefore: map[string]float64{source: 100},
	}
	path := &types.ProjectionPath{
		EffectiveModel:    model,
		TransactionEvents: []types.TransactionEvent{internalEvent},
	}
	rows := []types.ProjectionRow{
		{
			Date: "2026-02-01", IsHistorical: true, NetWorth: 100.005,
			AccountSnapshots:       []types.AccountSnapshot{{AccountID: source, Balance: 60.005}, {AccountID: other, Balance: 40.005}},
			ExternalInflowAmount:   10.005,
			ExternalOutflowAmount:  3.333,
			InternalTransferAmount: 0.004,
		},
		{
			Date: "2026-02-05", NetWorth: 96.671,
			AccountSnapshots: []types.AccountSnapshot{{AccountID: source, Balance: 56.671}, {AccountID: other, Balance: 40.005}},
		},
	}
	events := publicTransactionEvents(path)
	result := RenderProjectionResult(rows, events, model, map[string]float64{source: 60.005, other: 39.995}, "2026-02-05")

	// Internal values untouched by rendering.
	if rows[0].NetWorth != 100.005 || rows[0].AccountSnapshots[0].Balance != 60.005 {
		t.Fatalf("rendering mutated internal rows: %+v", rows[0])
	}
	if internalEvent.RequestedAmount != 10.005 || internalEvent.BalancesBefore[source] != 100 {
		t.Fatalf("wire build mutated internal event: %+v", internalEvent)
	}

	wireRow := result.Timeline.Rows[0]
	if wireRow.NetWorth != 100.01 || wireRow.AccountSnapshots[0].Balance != 60.01 || wireRow.AccountSnapshots[1].Balance != 40.01 {
		t.Fatalf("wire row = %+v, want cent-rounded balances", wireRow)
	}
	if wireRow.ExternalInflowAmount != 10.01 || wireRow.ExternalOutflowAmount != 3.33 || wireRow.InternalTransferAmount != 0 {
		t.Fatalf("wire row amounts = %+v", wireRow)
	}
	for _, summary := range result.AccountSummaries {
		assertCentExact(t, "summary starting", summary.StartingBalance)
		assertCentExact(t, "summary ending", summary.EndingBalance)
	}
	assertCentExact(t, "current net worth", result.Summary.CurrentNetWorth)
	assertCentExact(t, "final net worth", result.Summary.FinalNetWorth)

	// Totals are the sum of the rounded wire row values.
	var inflow, outflow, transfer float64
	for _, row := range result.Timeline.Rows {
		inflow += row.ExternalInflowAmount
		outflow += row.ExternalOutflowAmount
		transfer += row.InternalTransferAmount
	}
	if result.Totals.ExternalInflowAmount != money.Round(inflow) ||
		result.Totals.ExternalOutflowAmount != money.Round(outflow) ||
		result.Totals.InternalTransferAmount != money.Round(transfer) {
		t.Fatalf("totals = %+v, want sums of wire rows %.2f/%.2f/%.2f", result.Totals, inflow, outflow, transfer)
	}

	wireEvent := result.TransactionEvents[0]
	if wireEvent.RequestedAmount != 10.01 || wireEvent.RealizedAmount != 3.34 {
		t.Fatalf("wire event amounts = %v/%v, want 10.01/3.34", wireEvent.RequestedAmount, wireEvent.RealizedAmount)
	}
	if wireEvent.AccountDeltas[0].Delta != -3.34 {
		t.Fatalf("wire delta = %v, want -3.34", wireEvent.AccountDeltas[0].Delta)
	}
	// Fulfillment derives from rounded parts: 10.01 − 3.34 = 6.67.
	if wireEvent.Fulfillment == nil || wireEvent.Fulfillment.UnfulfilledAmount != 6.67 {
		t.Fatalf("wire fulfillment = %+v, want 6.67", wireEvent.Fulfillment)
	}
}

// TestWireJSONShapeMatchesGoldenKeys pins the JSON invariant: wire rows and
// events keep the previous keys and nesting exactly. The expected path set
// is the pre-cents golden shape plus destinationLimitedAmount, a typed field
// the old golden subset omitted but the serializer always emitted.
func TestWireJSONShapeMatchesGoldenKeys(t *testing.T) {
	payload := loadGolden(t, "deterministic.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	overrides := decodeOverrides(t, payload["overrides"])
	_, result, err := ProjectCore(model, settings, overrides, nil, nil, true)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var actual any
	if err := json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	got := flattenKeyPaths(actual, "result")
	want := map[string]bool{}
	for _, path := range []string{
		"result.accountSummaries",
		"result.accountSummaries[].accountId",
		"result.accountSummaries[].color",
		"result.accountSummaries[].enabled",
		"result.accountSummaries[].endingBalance",
		"result.accountSummaries[].name",
		"result.accountSummaries[].startingBalance",
		"result.evaluations",
		"result.evaluations.accountBalance",
		"result.evaluations.cycleFulfillment",
		"result.evaluations.financialIndependence",
		"result.evaluations.netWorthThreshold",
		"result.evaluations.netWorthThreshold[].deterministic",
		"result.evaluations.netWorthThreshold[].deterministic.alreadyMet",
		"result.evaluations.netWorthThreshold[].deterministic.firstReachedDate",
		"result.evaluations.netWorthThreshold[].deterministic.reached",
		"result.evaluations.netWorthThreshold[].diagnostics",
		"result.evaluations.netWorthThreshold[].instanceId",
		"result.evaluations.netWorthThreshold[].probabilistic",
		"result.evaluations.netWorthThreshold[].status",
		"result.evaluations.transactionFulfillment",
		"result.evaluations.transactionFulfillment[].deterministic",
		"result.evaluations.transactionFulfillment[].deterministic.completionRate",
		"result.evaluations.transactionFulfillment[].deterministic.destinationLimitedAmount",
		"result.evaluations.transactionFulfillment[].deterministic.firstUnderfulfilledDate",
		"result.evaluations.transactionFulfillment[].deterministic.realizedAmount",
		"result.evaluations.transactionFulfillment[].deterministic.requestedAmount",
		"result.evaluations.transactionFulfillment[].deterministic.unfulfilledAmount",
		"result.evaluations.transactionFulfillment[].diagnostics",
		"result.evaluations.transactionFulfillment[].instanceId",
		"result.evaluations.transactionFulfillment[].probabilistic",
		"result.evaluations.transactionFulfillment[].status",
		"result.milestones",
		"result.milestones.latestHistoricalDate",
		"result.milestones.projectionStartDate",
		"result.summary",
		"result.summary.currentNetWorth",
		"result.summary.finalNetWorth",
		"result.timeline",
		"result.timeline.rows",
		"result.timeline.rows[].accountSnapshots",
		"result.timeline.rows[].accountSnapshots[].accountId",
		"result.timeline.rows[].accountSnapshots[].balance",
		"result.timeline.rows[].date",
		"result.timeline.rows[].externalInflowAmount",
		"result.timeline.rows[].externalOutflowAmount",
		"result.timeline.rows[].internalTransferAmount",
		"result.timeline.rows[].isHistorical",
		"result.timeline.rows[].netWorth",
		"result.totals",
		"result.totals.externalInflowAmount",
		"result.totals.externalOutflowAmount",
		"result.totals.internalTransferAmount",
		"result.transactionEvents",
		"result.transactionEvents[].accountDeltas",
		"result.transactionEvents[].accountDeltas[].accountId",
		"result.transactionEvents[].accountDeltas[].delta",
		"result.transactionEvents[].date",
		"result.transactionEvents[].fulfillment",
		"result.transactionEvents[].fulfillment.unfulfilledAmount",
		"result.transactionEvents[].origin",
		"result.transactionEvents[].origin.transactionId",
		"result.transactionEvents[].realizedAmount",
		"result.transactionEvents[].requestedAmount",
		"result.transactionEvents[].sequence",
	} {
		want[path] = true
	}
	var missing, extra []string
	for path := range want {
		if !got[path] {
			missing = append(missing, path)
		}
	}
	for path := range got {
		if !want[path] {
			extra = append(extra, path)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("wire JSON shape changed: missing %v, extra %v", missing, extra)
	}
}

// flattenKeyPaths collects every object key path (arrays collapse to []).
func flattenKeyPaths(value any, path string) map[string]bool {
	out := map[string]bool{}
	switch node := value.(type) {
	case map[string]any:
		for key, sub := range node {
			child := path + "." + key
			out[child] = true
			for subPath := range flattenKeyPaths(sub, child) {
				out[subPath] = true
			}
		}
	case []any:
		for _, item := range node {
			for subPath := range flattenKeyPaths(item, path+"[]") {
				out[subPath] = true
			}
		}
	}
	return out
}

// TestResolveCurrentPositionCentsExact pins cent rounding for net worth,
// replayed balance, and the observed/available copies.
func TestResolveCurrentPositionCentsExact(t *testing.T) {
	available := 99.995
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: "cash", Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}},
		Checkpoints: []types.Checkpoint{
			{AccountID: "checking", Balance: 100.005, AvailableBalance: &available, ObservedAt: 1773133200},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
	position, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	if position.NetWorth != 100.01 || position.Accounts[0].Balance != 100.01 {
		t.Fatalf("position = %+v, want 100.01 net worth and balance", position)
	}
	if position.Accounts[0].ObservedBalance == nil || *position.Accounts[0].ObservedBalance != 100.01 {
		t.Fatalf("observed = %+v, want 100.01", position.Accounts[0].ObservedBalance)
	}
	if position.Accounts[0].AvailableBalance == nil || *position.Accounts[0].AvailableBalance != 100 {
		t.Fatalf("available = %+v, want 100.00", position.Accounts[0].AvailableBalance)
	}
	if position.Accounts[0].UnroundedBalance != 100.005 {
		t.Fatalf("unrounded balance = %v, want exact 100.005 internal value", position.Accounts[0].UnroundedBalance)
	}
}

// TestReportableUnfulfilledCentThreshold pins the penny-level rule: a
// shortfall counts only when it rounds to at least $0.01.
func TestReportableUnfulfilledCentThreshold(t *testing.T) {
	cases := []struct {
		requested float64
		realized  float64
		want      float64
	}{
		{0.004, 0, 0},
		{0.005, 0, 0.005},
		{0.49, 0, 0.49},
		{100, 100, 0},
	}
	for _, tc := range cases {
		event := &types.TransactionEvent{RequestedAmount: tc.requested, RealizedAmount: tc.realized}
		if got := reportableUnfulfilled(event); got != tc.want {
			t.Fatalf("reportableUnfulfilled(%v/%v) = %v, want %v", tc.requested, tc.realized, got, tc.want)
		}
	}
}

// TestComputePercentilesFromSortedCentsExact pins cent rounding of every
// percentile output after interpolation.
func TestComputePercentilesFromSortedCentsExact(t *testing.T) {
	bands := ComputePercentilesFromSorted([]float64{1.005, 2.675, 10.004, 99.995})
	for label, v := range map[string]float64{"p10": bands.P10, "p25": bands.P25, "p50": bands.P50, "p75": bands.P75, "p90": bands.P90} {
		assertCentExact(t, label, v)
	}
	single := ComputePercentilesFromSorted([]float64{42.005})
	if single.P50 != 42.01 {
		t.Fatalf("single-value P50 = %v, want 42.01", single.P50)
	}
}

// TestCycleAmountsCentsIdentity pins derived-from-rounded-parts identities
// and the cent within-budget comparison.
func TestCycleAmountsCentsIdentity(t *testing.T) {
	budget, recorded, scheduled, spent, remaining, shortfall, within := cycleAmountsCents(100.005, 40.004, 40.004)
	if budget != 100.01 || recorded != 40 || scheduled != 40 || spent != 80 || remaining != 20.01 || shortfall != 0 || !within {
		t.Fatalf("amounts = %v/%v/%v/%v/%v/%v within=%v", budget, recorded, scheduled, spent, remaining, shortfall, within)
	}
	_, _, _, spentOver, remainingOver, shortfallOver, withinOver := cycleAmountsCents(10.005, 6.004, 6.004)
	if spentOver != 12 || remainingOver != -1.99 || shortfallOver != 1.99 || withinOver {
		t.Fatalf("over amounts spent=%v remaining=%v shortfall=%v within=%v", spentOver, remainingOver, shortfallOver, withinOver)
	}
}

// TestTransactionFulfillmentCentsIdentity pins integer-cents accumulation:
// requested = realized + unfulfilled holds on the wire.
func TestTransactionFulfillmentCentsIdentity(t *testing.T) {
	source := "checking"
	transaction := types.Transaction{ID: "bill", Name: "Bill", SourceAccountID: &source, Enabled: true}
	account := types.Account{ID: source, Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay(source, "Checking")}
	event := types.TransactionEvent{
		Date: "2026-02-05", Sequence: 1,
		Origin:          types.TransactionOrigin{TransactionID: "bill"},
		RequestedAmount: 10.005, RealizedAmount: 3.333,
		AccountDeltas: []types.TransactionAccountDelta{{AccountID: source, Delta: -3.333}},
	}
	path := &types.ProjectionPath{
		EffectiveModel:    types.FinancialModel{Accounts: []types.Account{account}, Transactions: []types.Transaction{transaction}},
		TransactionEvents: []types.TransactionEvent{event},
	}
	result := EvaluateTransactionFulfillmentTimeline(types.TimelineFromPath(path), types.TransactionFulfillmentConfig{})
	if result.RequestedAmount != 10.01 || result.RealizedAmount != 3.33 || result.UnfulfilledAmount != 6.68 {
		t.Fatalf("result = %+v, want 10.01/3.33/6.68", result)
	}
	requestedCents, _ := money.Cents(result.RequestedAmount)
	realizedCents, _ := money.Cents(result.RealizedAmount)
	unfulfilledCents, _ := money.Cents(result.UnfulfilledAmount)
	if requestedCents != realizedCents+unfulfilledCents {
		t.Fatalf("identity broken: requested %d != realized %d + unfulfilled %d", requestedCents, realizedCents, unfulfilledCents)
	}
}

// TestFIResultCentsExact pins the FI wire pass: every money field cent-exact
// and derived fields summed from rounded parts.
func TestFIResultCentsExact(t *testing.T) {
	starting := 100.005
	ending := 50.004
	trajectory := []types.FIBalanceTrajectoryPoint{
		{Date: "2026-03-01", Accounts: []types.FIBalanceTrajectoryAccount{{AccountID: "a", Balance: 30.005}, {AccountID: "b", Balance: 20.004}}},
	}
	result := &FIAnalysisResult{
		Rows: []FIRow{{
			Date: "2026-02-01", NetWorth: 999.995, MinimumNetWorth: 500.001,
			AnnualDirectIncome: 1000.005, SelectedAssetBalance: 100.005,
			AnnualWithdrawalCapacity: 4.0002, TotalAnnualCapacity: 1004.0052,
			AnnualExpenseTarget: 900.004,
			AssetContributions: []FIAssetContribution{
				{AccountID: "a", Balance: 60.005, WithdrawalRate: 0.04, AnnualWithdrawalCapacity: 2.4002},
				{AccountID: "b", Balance: 40.004, WithdrawalRate: 0.04, AnnualWithdrawalCapacity: 1.60016},
			},
		}},
		RunOutcomes: []*FIRunOutcome{{
			CandidateDate:                    "2026-02-01",
			Status:                           "evaluated",
			StartingSelectedAssetBalance:     &starting,
			EndingSelectedAssetBalance:       &ending,
			StartingRealSelectedAssetBalance: &starting,
			EndingRealSelectedAssetBalance:   &ending,
			BalanceTrajectory:                &trajectory,
		}},
	}
	roundFIResultMoney(result)

	row := result.Rows[0]
	for label, v := range map[string]float64{
		"netWorth": row.NetWorth, "minimumNetWorth": row.MinimumNetWorth,
		"annualDirectIncome": row.AnnualDirectIncome, "selectedAssetBalance": row.SelectedAssetBalance,
		"annualWithdrawalCapacity": row.AnnualWithdrawalCapacity, "totalAnnualCapacity": row.TotalAnnualCapacity,
		"annualExpenseTarget": row.AnnualExpenseTarget,
	} {
		assertCentExact(t, label, v)
	}
	// 60.01 + 40.00 = 100.01 selected; capacities 2.40 + 1.60 = 4.00;
	// total = 1000.01 + 4.00.
	if row.SelectedAssetBalance != 100.01 || row.AnnualWithdrawalCapacity != 4 || row.TotalAnnualCapacity != 1004.01 {
		t.Fatalf("row derived amounts = %+v", row)
	}
	outcome := result.RunOutcomes[0]
	if *outcome.StartingSelectedAssetBalance != row.SelectedAssetBalance {
		t.Fatalf("starting balance %v != rounded row balance %v", *outcome.StartingSelectedAssetBalance, row.SelectedAssetBalance)
	}
	// Ending selected sums the rounded trajectory endpoint: 30.01 + 20.00.
	if *outcome.EndingSelectedAssetBalance != 50.01 {
		t.Fatalf("ending balance = %v, want 50.01 from rounded trajectory", *outcome.EndingSelectedAssetBalance)
	}
	assertCentExact(t, "trajectory balance", trajectory[0].Accounts[0].Balance)
}

// TestFlowGraphCentsExact pins cent-exactness of every flow-graph amount.
func TestFlowGraphCentsExact(t *testing.T) {
	path, result, err := ProjectRawFinancialModel(flowTestModel(), flowTestSettings(), types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	graph, err := BuildFlowGraphWithLinks(&path.EffectiveModel, InternalTransactionEvents(result.TransactionEvents), InternalProjectionRows(result.Timeline.Rows), "2026-01-01", "2026-12-31", nil)
	if err != nil {
		t.Fatalf("build flow graph: %v", err)
	}
	for _, node := range graph.Nodes {
		assertCentExact(t, "node inflow", node.Inflow)
		assertCentExact(t, "node outflow", node.Outflow)
	}
	for _, edge := range graph.Edges {
		assertCentExact(t, "edge amount", edge.Amount)
		for _, sourceRecord := range edge.Sources {
			assertCentExact(t, "source requested", sourceRecord.RequestedAmount)
			assertCentExact(t, "source realized", sourceRecord.RealizedAmount)
		}
	}
	for _, unmatched := range graph.Unmatched {
		assertCentExact(t, "unmatched realized", unmatched.RealizedAmount)
	}
	assertCentExact(t, "totals actual inflow", graph.Totals.Actual.Inflow)
	assertCentExact(t, "totals projected outflow", graph.Totals.Projected.Outflow)
	assertCentExact(t, "totals unmatched", graph.Totals.Unmatched)
	assertCentExact(t, "reconciliation events inflow", graph.Reconciliation.EventsInflow)
	assertCentExact(t, "reconciliation edges transfer", graph.Reconciliation.EdgesTransfer)
}

// TestPaymentCandidateCentsExact pins cent-exact candidate amounts derived
// through integer cents from a sub-cent literal.
func TestPaymentCandidateCentsExact(t *testing.T) {
	checking, card := "checking", "card"
	posted := statementTestTime(t, "2026-02-02")
	model := &types.FinancialModel{
		Accounts: []types.Account{
			{ID: checking, Kind: types.AccountKindCash, Enabled: true},
			{ID: card, Kind: types.AccountKindCreditCard, Enabled: true},
		},
		Transactions: []types.Transaction{
			{ID: "pay", Name: "Card payment", SourceAccountID: &checking, Destinations: []string{card},
				Amount: statementTestAmount("100.005"), PostedTime: posted, TransactionTime: posted, Enabled: true},
		},
	}
	statement := derivedStatement(t, card, "2026-01-31", 100.01)
	candidate := StatementPaymentCandidate(model, nil, statement, "pay", map[string]string{})
	if candidate == nil {
		t.Fatal("missing payment candidate")
	}
	if candidate.Amount != 100.01 || candidate.AmountDelta != 0 {
		t.Fatalf("candidate = %+v, want amount 100.01 delta 0", candidate)
	}
	assertCentExact(t, "candidate amount", candidate.Amount)
	assertCentExact(t, "candidate delta", candidate.AmountDelta)
}

// TestFundingGapRoundedPartsBoundary pins D1-F1: the reportable predicate
// and every emitted amount derive from the same rounded parts, so a
// reported gap can never render a zero shortfall. Requested 1.01 / realized
// 1.005 has an exact shortfall of ≈0.005 (rounds to 1¢) but both parts
// round to 1.01, so it is not reportable; 1.02 / 1.005 is reportable at
// exactly 0.01.
func TestFundingGapRoundedPartsBoundary(t *testing.T) {
	cases := []struct {
		name      string
		requested float64
		realized  float64
		wantWire  float64
	}{
		{name: "exact half-cent rounds away in parts but nets zero", requested: 1.01, realized: 1.005, wantWire: 0},
		{name: "one cent of rounded-parts shortfall", requested: 1.02, realized: 1.005, wantWire: 0.01},
		{name: "equal halves", requested: 1.005, realized: 1.005, wantWire: 0},
		{name: "half cent requested, nothing realized", requested: 0.005, realized: 0, wantWire: 0.01},
		{name: "half-cent pair one cent apart", requested: 2.675, realized: 2.665, wantWire: 0.01},
		{name: "clear gap", requested: 10.005, realized: 3.335, wantWire: 6.67},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "checking"
			floor := 0.0
			transaction := types.Transaction{ID: "bill", Name: "Bill", SourceAccountID: &source, Enabled: true}
			account := types.Account{ID: source, Name: "Checking", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay(source, "Checking")}
			event := types.TransactionEvent{
				Date: "2026-02-05", Sequence: 1,
				Origin:          types.TransactionOrigin{TransactionID: transaction.ID},
				RequestedAmount: tc.requested, RealizedAmount: tc.realized,
				AccountDeltas:  []types.TransactionAccountDelta{{AccountID: source, Delta: -tc.realized}},
				BalancesBefore: map[string]float64{source: 0},
			}
			path := &types.ProjectionPath{
				EffectiveModel:    types.FinancialModel{Accounts: []types.Account{account}, Transactions: []types.Transaction{transaction}},
				TransactionEvents: []types.TransactionEvent{event},
			}

			evaluated := evaluateTransactionEvents(path)
			if len(evaluated) != 1 {
				t.Fatalf("evaluated = %d, want 1", len(evaluated))
			}
			reportable := evaluated[0].unfulfilled > 0
			if reportable != (tc.wantWire >= 0.01) {
				t.Fatalf("predicate reportable=%v disagrees with expected wire %v", reportable, tc.wantWire)
			}

			public := publicTransactionEvents(path)
			if len(public) != 1 || public[0].Fulfillment == nil {
				t.Fatalf("public events = %+v", public)
			}
			AttachFundingGapEvidence(path, public, map[string]float64{source: 0})
			wire := public[0].Fulfillment.UnfulfilledAmount
			if wire != tc.wantWire {
				t.Fatalf("Fulfillment.UnfulfilledAmount = %v, want %v", wire, tc.wantWire)
			}
			if (wire >= 0.01) != reportable {
				t.Fatalf("predicate (%v) and emitted fulfillment (%v) disagree", reportable, wire)
			}
			if reportable {
				if public[0].FundingGap == nil {
					t.Fatal("reportable gap carries no funding-gap evidence")
				}
				if public[0].FundingGap.UnfulfilledAmount != wire {
					t.Fatalf("FundingGap.UnfulfilledAmount = %v, want %v", public[0].FundingGap.UnfulfilledAmount, wire)
				}
			} else if public[0].FundingGap != nil {
				t.Fatalf("non-reportable event carries funding-gap evidence %+v", public[0].FundingGap)
			}

			evaluation := EvaluateTransactionFulfillmentTimeline(types.TimelineFromPath(path), types.TransactionFulfillmentConfig{})
			if evaluation.UnfulfilledAmount != wire {
				t.Fatalf("evaluation unfulfilled = %v, want wire %v", evaluation.UnfulfilledAmount, wire)
			}
			if (evaluation.FirstUnderfulfilledDate != nil) != reportable {
				t.Fatalf("firstUnderfulfilledDate present=%v, want reportable=%v", evaluation.FirstUnderfulfilledDate != nil, reportable)
			}
		})
	}
}
