package integration

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func readProfileView(t *testing.T, status int, body []byte) types.FinancialProfileView {
	t.Helper()
	if status != 200 {
		t.Fatalf("profile response = %d %s", status, body)
	}
	var view types.FinancialProfileView
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("profile body = %s: %v", body, err)
	}
	return view
}

func TestFinancialProfileHTTPDefaultsAndReplace(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	const path = "/v1/financial-profile"

	got := doRowRequest(t, handler, http.MethodGet, path, "")
	view := readProfileView(t, got.Code, got.Body.Bytes())
	if view.Profile.City != nil || view.Profile.MonthlySavingsGoal != 0 ||
		view.Profile.StatedAnnualIncome != nil || view.Profile.OnboardedAt != nil {
		t.Fatalf("default profile = %+v", view.Profile)
	}
	if view.LikelyIncome != nil || view.LikelyIncomeUnavailable != "no-evidence" {
		t.Fatalf("default likely income = %+v unavailable %q", view.LikelyIncome, view.LikelyIncomeUnavailable)
	}

	// The server re-derives the canonical city fields from the dataset and
	// ignores client-sent text.
	const valid = `{"city":{"geonameId":5128581,"name":"Wrong","region":"Wrong","countryCode":"XX","country":"Wrong"},"monthlySavingsGoal":450.25,"statedAnnualIncome":95000,"onboardedAt":"2026-12-01T12:00:00Z"}`
	saved := doRowRequest(t, handler, http.MethodPut, path, valid)
	view = readProfileView(t, saved.Code, saved.Body.Bytes())
	if view.Profile.City == nil || view.Profile.City.Name != "New York City" ||
		view.Profile.City.Region != "New York" || view.Profile.City.CountryCode != "US" ||
		view.Profile.City.Country != "United States" {
		t.Fatalf("canonical city = %+v", view.Profile.City)
	}
	if view.Profile.MonthlySavingsGoal != 450.25 || view.Profile.StatedAnnualIncome == nil ||
		*view.Profile.StatedAnnualIncome != 95000 || view.Profile.OnboardedAt == nil ||
		*view.Profile.OnboardedAt != "2026-12-01T12:00:00Z" {
		t.Fatalf("saved profile = %+v", view.Profile)
	}

	loaded := doRowRequest(t, handler, http.MethodGet, path, "")
	if reloaded := readProfileView(t, loaded.Code, loaded.Body.Bytes()); reloaded.Profile.MonthlySavingsGoal != 450.25 {
		t.Fatalf("reloaded profile = %+v", reloaded.Profile)
	}

	// Explicit nulls clear the nullable fields.
	const cleared = `{"city":null,"monthlySavingsGoal":10,"statedAnnualIncome":null,"onboardedAt":null}`
	put := doRowRequest(t, handler, http.MethodPut, path, cleared)
	view = readProfileView(t, put.Code, put.Body.Bytes())
	if view.Profile.City != nil || view.Profile.MonthlySavingsGoal != 10 ||
		view.Profile.StatedAnnualIncome != nil || view.Profile.OnboardedAt != nil {
		t.Fatalf("cleared profile = %+v", view.Profile)
	}
}

func TestFinancialProfileHTTPValidation(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	const path = "/v1/financial-profile"

	// The supported maximum, 1e15, is accepted on both money fields.
	if got := doRowRequest(t, handler, http.MethodPut, path,
		`{"city":null,"monthlySavingsGoal":1e15,"statedAnnualIncome":1e15,"onboardedAt":null}`); got.Code != 200 {
		t.Fatalf("PUT at 1e15 = %d %s, want 200", got.Code, got.Body.String())
	}
	// Reset to zero for the rejection checks below.
	if got := doRowRequest(t, handler, http.MethodPut, path,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":null,"onboardedAt":null}`); got.Code != 200 {
		t.Fatalf("PUT reset = %d %s, want 200", got.Code, got.Body.String())
	}

	for _, payload := range []string{
		`{"city":null,"monthlySavingsGoal":-1,"statedAnnualIncome":null,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":1000000000000001,"statedAnnualIncome":null,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":1.000000000000001e15,"statedAnnualIncome":null,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":1000000000000001,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":1.000000000000001e15,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":-5,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":null,"onboardedAt":"bogus"}`,
		`{"city":{"geonameId":999999999,"name":"Nowhere","region":"","countryCode":"XX","country":"Nowhere"},"monthlySavingsGoal":0,"statedAnnualIncome":null,"onboardedAt":null}`,
		`{"city":null,"monthlySavingsGoal":0,"statedAnnualIncome":null,"onboardedAt":null,"unknownField":100}`,
	} {
		if got := doRowRequest(t, handler, http.MethodPut, path, payload); got.Code != 422 {
			t.Errorf("PUT %s = %d %s, want 422", payload, got.Code, got.Body.String())
		}
	}
	// Rejected writes store nothing; the accepted reset persists.
	got := doRowRequest(t, handler, http.MethodGet, path, "")
	if view := readProfileView(t, got.Code, got.Body.Bytes()); view.Profile.MonthlySavingsGoal != 0 || view.Profile.City != nil {
		t.Fatalf("profile after rejected writes = %+v", view.Profile)
	}

	readOnly := New(database, Config{ReadOnly: true})
	const valid = `{"city":null,"monthlySavingsGoal":10,"statedAnnualIncome":null,"onboardedAt":null}`
	if got := doRowRequest(t, readOnly, http.MethodPut, path, valid); got.Code != 403 {
		t.Fatalf("read-only PUT = %d, want 403", got.Code)
	}
	if got := doRowRequest(t, readOnly, http.MethodGet, path, ""); got.Code != 200 {
		t.Fatalf("read-only GET = %d, want 200", got.Code)
	}
}

func TestCitySearchHTTP(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})

	readCities := func(status int, body []byte) []types.ProfileCity {
		t.Helper()
		if status != 200 {
			t.Fatalf("cities response = %d %s", status, body)
		}
		var doc struct {
			Cities []types.ProfileCity `json:"cities"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatalf("cities body = %s: %v", body, err)
		}
		return doc.Cities
	}

	accented := doRowRequest(t, handler, http.MethodGet, "/v1/cities?q=M%C3%BCnchen", "")
	cities := readCities(accented.Code, accented.Body.Bytes())
	if len(cities) == 0 || cities[0].Name != "Munich" {
		t.Fatalf("accented search = %+v, want Munich first", cities)
	}

	short := doRowRequest(t, handler, http.MethodGet, "/v1/cities?q=a", "")
	if cities := readCities(short.Code, short.Body.Bytes()); len(cities) != 0 {
		t.Fatalf("short search = %+v, want empty", cities)
	}

	clamped := doRowRequest(t, handler, http.MethodGet, "/v1/cities?q=san&limit=100", "")
	if cities := readCities(clamped.Code, clamped.Body.Bytes()); len(cities) == 0 || len(cities) > 20 {
		t.Fatalf("clamped search = %d cities, want 1..20", len(cities))
	}

	// The read-only kill switch never blocks a read.
	readOnly := New(database, Config{ReadOnly: true})
	if got := doRowRequest(t, readOnly, http.MethodGet, "/v1/cities?q=york", ""); got.Code != 200 {
		t.Fatalf("read-only city search = %d, want 200", got.Code)
	}
}
