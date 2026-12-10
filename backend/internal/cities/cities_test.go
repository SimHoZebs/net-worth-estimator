package cities

import (
	"testing"
	"time"
)

func TestSearchExactNameRanksFirst(t *testing.T) {
	// "york" is an exact name for York (United Kingdom) and a prefix of
	// Yorktown and related names; the exact match must lead despite its
	// smaller population.
	results := Search("york", 8)
	if len(results) == 0 {
		t.Fatal("search returned no cities")
	}
	if results[0].Name != "York" {
		t.Fatalf("first result = %+v, want exact York", results[0])
	}
}

func TestSearchIsCaseAndAccentInsensitive(t *testing.T) {
	accented := Search("München", 8) // NFC: precomposed ü
	if len(accented) == 0 || accented[0].Name != "Munich" {
		t.Fatalf("accented search = %+v, want Munich first", accented)
	}
	decomposed := Search("München", 8) // NFD: u + combining diaeresis
	if len(decomposed) == 0 || decomposed[0].Name != "Munich" {
		t.Fatalf("NFD search = %+v, want Munich first", decomposed)
	}
	plain := Search("MUNI", 8)
	if len(plain) == 0 || plain[0].Name != "Munich" {
		t.Fatalf("uppercase search = %+v, want Munich first", plain)
	}
	ascii := Search("munchen", 8)
	found := false
	for _, c := range ascii {
		if c.Name == "Munich" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ascii-name search = %+v, want Munich among results", ascii)
	}
}

func TestSearchShortQueryReturnsEmpty(t *testing.T) {
	for _, q := range []string{"", " ", "a", " é "} {
		if got := Search(q, 8); len(got) != 0 {
			t.Errorf("search %q = %+v, want empty", q, got)
		}
	}
}

func TestSearchLimitClamps(t *testing.T) {
	if got := Search("san", 0); len(got) == 0 || len(got) > 8 {
		t.Fatalf("default limit = %d results, want 1..8", len(got))
	}
	if got := Search("san", 100); len(got) == 0 || len(got) > 20 {
		t.Fatalf("clamped limit = %d results, want 1..20", len(got))
	}
}

func TestByIDCanonicalizes(t *testing.T) {
	city, ok := ByID(5128581) // New York City
	if !ok {
		t.Fatal("New York City id not found")
	}
	if city.Name != "New York City" || city.CountryCode != "US" || city.Region == "" || city.Country == "" {
		t.Fatalf("canonical city = %+v", city)
	}
	if _, ok := ByID(-1); ok {
		t.Fatal("negative id found a city")
	}
	if _, ok := ByID(999999999); ok {
		t.Fatal("unknown id found a city")
	}
}

func TestSearchIsFastEnough(t *testing.T) {
	if Count() < 30000 {
		t.Fatalf("dataset holds %d cities, want at least 30000", Count())
	}
	for _, q := range []string{"new", "san", "münchen", "springfield", "york"} {
		best := time.Hour
		for attempt := 0; attempt < 5; attempt++ {
			start := time.Now()
			_ = Search(q, 8)
			if elapsed := time.Since(start); elapsed < best {
				best = elapsed
			}
		}
		if best > 5*time.Millisecond {
			t.Fatalf("search %q best of five took %v, want under 5ms", q, best)
		}
	}
}
