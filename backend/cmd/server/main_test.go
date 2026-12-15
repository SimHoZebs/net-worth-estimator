package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/origin"
)

func TestParseAllowedOriginsNormalizesAndDeduplicates(t *testing.T) {
	got, err := origin.ParseAllowedOrigins(" https://APP.example.com:0443/, http://localhost:080, https://app.example.com ")
	if err != nil {
		t.Fatalf("parse allowed origins: %v", err)
	}
	want := []string{"https://app.example.com", "http://localhost"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("origins = %v, want %v", got, want)
	}
}

func TestParseReadOnlyAcceptsTruthyValues(t *testing.T) {
	for _, value := range []string{"1", "true", "TRUE", " yes "} {
		if !parseReadOnly(value) {
			t.Fatalf("parseReadOnly(%q) = false, want true", value)
		}
	}
}

func TestParseReadOnlyDefaultsToWritable(t *testing.T) {
	for _, value := range []string{"", "0", "false", "no", "banana"} {
		if parseReadOnly(value) {
			t.Fatalf("parseReadOnly(%q) = true, want false", value)
		}
	}
}

func TestNextSyncDelayTargetsSixHourBoundaries(t *testing.T) {
	morning := time.Date(2026, 8, 5, 1, 0, 0, 0, time.UTC)
	delay := nextSyncDelay(morning, 15)
	if delay != 5*time.Hour+15*time.Minute {
		t.Fatalf("delay = %v, want 5h15m", delay)
	}
	onBoundary := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	if delay := nextSyncDelay(onBoundary, 0); delay != 0 {
		t.Fatalf("delay = %v, want 0", delay)
	}
	afternoon := time.Date(2026, 8, 5, 13, 0, 0, 0, time.UTC)
	if delay := nextSyncDelay(afternoon, 0); delay != 5*time.Hour {
		t.Fatalf("delay = %v, want 5h", delay)
	}
	lateNight := time.Date(2026, 8, 5, 23, 30, 0, 0, time.UTC)
	if delay := nextSyncDelay(lateNight, 10); delay != 40*time.Minute {
		t.Fatalf("delay = %v, want 40m", delay)
	}
}

func TestGmailFrontendBaseURLComposesMountPath(t *testing.T) {
	for _, tc := range []struct {
		name         string
		publicURL    string
		frontendPath string
		want         string
	}{
		{"root mount", "https://app.example", "", "https://app.example"},
		{"root mount trailing slashes", "https://app.example/", "/", "https://app.example"},
		{"shared domain mount", "https://example.com", "/app", "https://example.com/app"},
		{"shared domain mount trimmed", "https://example.com/", "/app/", "https://example.com/app"},
		{"nested mount", "https://example.com", "/apps/v2-beta_x.y~z", "https://example.com/apps/v2-beta_x.y~z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := gmailFrontendBaseURL(tc.publicURL, tc.frontendPath)
			if err != nil {
				t.Fatalf("gmailFrontendBaseURL(%q, %q): %v", tc.publicURL, tc.frontendPath, err)
			}
			if got != tc.want {
				t.Fatalf("gmailFrontendBaseURL(%q, %q) = %q, want %q", tc.publicURL, tc.frontendPath, got, tc.want)
			}
		})
	}
}

func TestGmailFrontendBaseURLRejectsInvalidMountPath(t *testing.T) {
	for _, value := range []string{
		"app",
		"app/",
		"//app",
		"/app//v2",
		"/app v2",
		"/app?mount=1",
		"/app#fragment",
		"/app%20v2",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := gmailFrontendBaseURL("https://example.com", value); err == nil {
				t.Fatalf("gmailFrontendBaseURL with path %q returned no error", value)
			}
		})
	}
}

func TestParseAllowedOriginsRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{
		"*",
		"null",
		"https://",
		"http://:8787",
		"https://app.example.com:65536",
		"ftp://app.example.com",
		"https://user@app.example.com",
		"https://app.example.com/path",
		"https://app.example.com?query",
		"https://app.example.com#fragment",
		"https://app.example.com,,https://other.example.com",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := origin.ParseAllowedOrigins(value); err == nil {
				t.Fatalf("ParseAllowedOrigins(%q) returned no error", value)
			}
		})
	}
}
