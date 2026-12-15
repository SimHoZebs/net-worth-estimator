package domain

import (
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPublicTransactionFulfillmentMatchesEvaluation(t *testing.T) {
	cases := []struct {
		name             string
		requested        float64
		realized         float64
		endingBalance    float64
		floor            float64
		capped           bool
		destinationLimit bool
		missingSource    bool
		unfulfilled      float64
	}{
		{name: "fully funded", requested: 200, realized: 200, endingBalance: 300},
		{name: "partial payment", requested: 200, realized: 100, unfulfilled: 100},
		{name: "protected balance", requested: 200, realized: 100, endingBalance: 400, floor: 400, unfulfilled: 100},
		{name: "annual limit", requested: 200, realized: 100, endingBalance: 900, capped: true, unfulfilled: 100},
		{name: "destination ceiling", requested: 200, realized: 100, endingBalance: 900, destinationLimit: true},
		{name: "missing source", requested: 200, missingSource: true, unfulfilled: 200},
		{name: "below one-cent reportable threshold", requested: 100.004, realized: 100},
		{name: "fifty-cent shortfall reports at cents", requested: 100.25, realized: 99.75, unfulfilled: 0.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "checking"
			transaction := types.Transaction{ID: "bill", Name: "Bill", SourceAccountID: &source, Enabled: true}
			account := types.Account{ID: source, Name: "Checking", Kind: types.AccountKindCash, MinBalance: &tc.floor, Enabled: true, Display: types.PassthroughDisplay(source, "Checking")}
			event := types.TransactionEvent{
				Date: "2026-02-05", Sequence: 1,
				Origin:          types.TransactionOrigin{TransactionID: transaction.ID},
				RequestedAmount: tc.requested, RealizedAmount: tc.realized,
				AccountDeltas: []types.TransactionAccountDelta{{AccountID: source, Delta: -tc.realized}},
			}
			row := types.ProjectionRow{
				Date:             event.Date,
				AccountSnapshots: []types.AccountSnapshot{{AccountID: source, Balance: tc.endingBalance}},
			}
			model := types.FinancialModel{Accounts: []types.Account{account}}
			if tc.missingSource {
				model.Accounts = nil
				row.AccountSnapshots = nil
			}
			if tc.destinationLimit {
				ceiling := tc.realized
				transaction.Destinations = []string{"loan"}
				model.Accounts = append(model.Accounts, types.Account{ID: "loan", Name: "Loan", MaxBalance: &ceiling, Enabled: true, Display: types.PassthroughDisplay("loan", "Loan")})
				row.AccountSnapshots = append(row.AccountSnapshots, types.AccountSnapshot{AccountID: "loan", Balance: ceiling})
				event.AccountDeltas = append(event.AccountDeltas, types.TransactionAccountDelta{AccountID: "loan", Delta: tc.realized})
			}
			if tc.capped {
				cap := tc.realized
				model.Schedules = []types.Schedule{{
					ID: transaction.ID, Name: transaction.Name, SourceAccountID: transaction.SourceAccountID,
					AnnualCap: &cap, Enabled: true,
				}}
			} else {
				model.Transactions = []types.Transaction{transaction}
			}
			path := &types.ProjectionPath{
				EffectiveModel: model, Rows: []types.ProjectionRow{row},
				TransactionEvents: []types.TransactionEvent{event},
			}
			public := publicTransactionEvents(path)[0]
			evaluation := EvaluateTransactionFulfillmentTimeline(types.TimelineFromPath(path), types.TransactionFulfillmentConfig{})
			if public.Fulfillment == nil {
				t.Fatal("public event has no fulfillment assessment")
			}
			if public.Fulfillment.UnfulfilledAmount != tc.unfulfilled {
				t.Fatalf("unfulfilled = %v, want %v", public.Fulfillment.UnfulfilledAmount, tc.unfulfilled)
			}
			if public.Fulfillment.UnfulfilledAmount != evaluation.UnfulfilledAmount {
				t.Fatalf("public fulfillment %+v differs from evaluation %+v", public.Fulfillment, evaluation)
			}
			if path.TransactionEvents[0].Fulfillment != nil {
				t.Fatal("public adaptation mutated the evaluator-facing path")
			}
		})
	}
}

func TestPublicTransactionFulfillmentDoesNotDependOnConfiguredEvaluations(t *testing.T) {
	payload := loadGolden(t, "checkpoints.json")
	model := decodeModel(t, payload["model"])
	settings := decodeSettings(t, payload["settings"])
	floor := 2400.0
	for index := range model.Accounts {
		if model.Accounts[index].ID == "checking" {
			model.Accounts[index].MinBalance = &floor
		}
	}
	var baseline []types.TransactionEventWire
	for _, mode := range []string{"absent", "disabled", "selected subset", "all transactions"} {
		t.Run(mode, func(t *testing.T) {
			model.Evaluations = types.EmptyEvaluationTables()
			if mode != "absent" {
				config := map[string]any{"transactionIds": nil}
				if mode == "selected subset" {
					config["transactionIds"] = []any{"salary"}
				}
				model.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{{
					InstanceID: "fulfillment", Name: "Fulfillment", Enabled: mode != "disabled", Config: config,
				}}
			}
			_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.TransactionEvents) == 0 {
				t.Fatal("projection has no transaction events")
			}
			foundShortfall := false
			for _, event := range result.TransactionEvents {
				if event.Fulfillment == nil {
					t.Fatalf("event has no fulfillment assessment: %+v", event)
				}
				foundShortfall = foundShortfall || event.Fulfillment.UnfulfilledAmount > 0
			}
			if !foundShortfall {
				t.Fatal("expected an always-on shortfall outside the salary-only evaluation")
			}
			if baseline == nil {
				baseline = result.TransactionEvents
			} else if !reflect.DeepEqual(result.TransactionEvents, baseline) {
				t.Fatal("configured evaluation changed public fulfillment evidence")
			}
			if mode == "selected subset" {
				envelope := result.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment][0]
				deterministic := envelope.Deterministic.(*types.TransactionFulfillmentPathResult)
				if deterministic.UnfulfilledAmount != 0 {
					t.Fatalf("salary-only evaluation = %+v", deterministic)
				}
			}
		})
	}
}
