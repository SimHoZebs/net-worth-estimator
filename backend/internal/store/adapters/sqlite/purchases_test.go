package sqlite

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPurchaseEvaluationPersistsThroughRowAndModelWrites(t *testing.T) {
	database := openTestStore(t)
	item := store.EvaluationUpdate{Type: types.EvaluationTypePlannedPurchases, InstanceID: "purchases", Name: "Purchases", Enabled: true, Config: map[string]any{}}
	if _, err := database.CreateEvaluation(item); err != nil {
		t.Fatal(err)
	}
	model, err := database.LoadModel()
	if err != nil || len(model.Evaluations.PlannedPurchases) != 1 {
		t.Fatalf("model: %+v %v", model, err)
	}
	before := model.Evaluations
	loaded, err := database.ImportModel(model)
	if err != nil || !reflect.DeepEqual(before, loaded.Evaluations) {
		t.Fatalf("model replacement lost evaluation: %+v %v", loaded, err)
	}
}

func TestStandalonePurchasePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "purchases.db")
	database := openSQLiteStoreAt(t, path)
	seedAccount(t, database, "checking")
	account := "checking"
	purchase := types.PlannedPurchase{ID: "01900000-0000-7000-8000-000000000021", Name: "Laptop", FundingAccountID: &account, Cost: 500, EarliestDate: "2026-02-01", Priority: 7, Enabled: true}
	if _, err := database.CreatePlannedPurchase(purchase); err != nil {
		t.Fatal(err)
	}
	if err := database.application.Close(); err != nil {
		t.Fatal(err)
	}
	database = reopenSQLiteStoreAt(t, path)
	loaded, err := database.LoadModel()
	if err != nil || len(loaded.Transactions) != 0 || len(loaded.PlannedPurchases) != 1 || !reflect.DeepEqual(loaded.PlannedPurchases[0], purchase) {
		t.Fatalf("loaded = %+v %v", loaded, err)
	}
	purchase.Priority = 1
	if _, err := database.UpdatePlannedPurchase(purchase); err != nil {
		t.Fatal(err)
	}
	loaded, err = database.LoadModel()
	if err != nil || loaded.PlannedPurchases[0].Priority != 1 {
		t.Fatalf("updated = %+v %v", loaded, err)
	}
	if err := database.DeletePlannedPurchase(purchase.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTransaction(testTransactionFixture(purchase.ID)); err != nil {
		t.Fatal(err)
	}
	loaded, err = database.LoadModel()
	if err != nil || len(loaded.PlannedPurchases) != 0 || len(loaded.Transactions) != 1 {
		t.Fatalf("stale purchase survived: %+v %v", loaded, err)
	}
}
