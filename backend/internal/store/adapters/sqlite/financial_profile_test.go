package sqlite

import (
	"math"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestFinancialProfileAcceptsMaximumAndRejectsAbove(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "profile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	maximum := types.MaxFinancialProfileMoney
	if err := database.SetFinancialProfile(types.FinancialProfile{MonthlySavingsGoal: maximum, StatedAnnualIncome: &maximum}); err != nil {
		t.Fatalf("1e15 rejected: %v", err)
	}
	got, err := database.GetFinancialProfile()
	if err != nil || got == nil || got.MonthlySavingsGoal != maximum || got.StatedAnnualIncome == nil || *got.StatedAnnualIncome != maximum {
		t.Fatalf("1e15 round trip = %+v, %v", got, err)
	}
}

func TestFinancialProfilePersistValidateAndSurviveModelReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := database.GetFinancialProfile()
	if err != nil || empty != nil {
		t.Fatalf("fresh = %v, %v", empty, err)
	}
	onboarded := "2026-12-01T12:00:00Z"
	stated := 95000.0
	profile := types.FinancialProfile{
		City:               &types.ProfileCity{GeonameID: 5128581, Name: "New York City", Region: "New York", CountryCode: "US", Country: "United States"},
		MonthlySavingsGoal: 450.25,
		StatedAnnualIncome: &stated,
		OnboardedAt:        &onboarded,
	}
	if err := database.SetFinancialProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	database, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	got, err := database.GetFinancialProfile()
	if err != nil || !reflect.DeepEqual(got, &profile) {
		t.Fatalf("reload = %#v, %v", got, err)
	}

	negative := -1.0
	tooLarge := types.MaxFinancialProfileMoney + 1
	bogusStamp := "not-a-timestamp"
	for _, invalid := range []types.FinancialProfile{
		{MonthlySavingsGoal: -1},
		{MonthlySavingsGoal: math.NaN()},
		{MonthlySavingsGoal: math.Inf(1)},
		{MonthlySavingsGoal: tooLarge},
		{StatedAnnualIncome: &negative},
		{StatedAnnualIncome: &tooLarge},
		{OnboardedAt: &bogusStamp},
		{City: &types.ProfileCity{GeonameID: 999999999}},
		{City: &types.ProfileCity{GeonameID: 0}},
	} {
		if err := database.SetFinancialProfile(invalid); err == nil {
			t.Errorf("saved invalid profile: %+v", invalid)
		}
	}
	got, err = database.GetFinancialProfile()
	if err != nil || !reflect.DeepEqual(got, &profile) {
		t.Fatalf("invalid writes changed the profile = %#v, %v", got, err)
	}

	// The profile describes the person, not the model: clearing and
	// replacing the model leave it untouched.
	if err := database.Clear(); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetFinancialProfile()
	if err != nil || !reflect.DeepEqual(got, &profile) {
		t.Fatalf("clear changed the profile = %#v, %v", got, err)
	}
	if _, err := database.ImportModel(&types.FinancialModel{}); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetFinancialProfile()
	if err != nil || !reflect.DeepEqual(got, &profile) {
		t.Fatalf("import changed the profile = %#v, %v", got, err)
	}
}

func TestFinancialProfileDecodeRequiresCurrentDocument(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`{}`,
		`{"monthlySavingsGoal":100}`,
		`{"city":null,"monthlySavingsGoal":-1,"statedAnnualIncome":null,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":100,"statedAnnualIncome":null,"onboardedAt":"bogus"}`,
		`{"city":{"geonameId":999999999,"name":"Nowhere","region":"","countryCode":"XX","country":"Nowhere"},"monthlySavingsGoal":100,"statedAnnualIncome":null,"onboardedAt":null}`,
	} {
		if profile, err := decodeFinancialProfile(raw); err == nil {
			t.Errorf("decoded invalid document %s: %+v", raw, profile)
		}
	}
	profile, err := decodeFinancialProfile(`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":null,"onboardedAt":null}`)
	if err != nil || profile == nil || profile.MonthlySavingsGoal != 0 || profile.City != nil {
		t.Fatalf("defaults document = %+v, %v", profile, err)
	}
}
