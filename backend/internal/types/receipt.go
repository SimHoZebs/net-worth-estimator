package types

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// ReceiptDetails are evidence, not simulation inputs. Money uses exact USD cents.
type ReceiptDetails struct {
	Merchant      string        `json:"merchant" maxLength:"200"`
	Date          string        `json:"date" maxLength:"10"`
	Currency      string        `json:"currency" maxLength:"3"`
	TotalCents    *int64        `json:"totalCents"`
	SubtotalCents *int64        `json:"subtotalCents"`
	TaxCents      *int64        `json:"taxCents"`
	TipCents      *int64        `json:"tipCents"`
	DiscountCents *int64        `json:"discountCents"`
	Items         []ReceiptItem `json:"items" maxItems:"200"`
}

type ReceiptItem struct {
	Description    string   `json:"description" maxLength:"300"`
	Quantity       *float64 `json:"quantity"`
	UnitPriceCents *int64   `json:"unitPriceCents"`
	TotalCents     *int64   `json:"totalCents"`
	Category       string   `json:"category" maxLength:"80" enum:",INCOME,TRANSFER_IN_ACCOUNT_TRANSFER,TRANSFER_IN_FROM_PEOPLE,TRANSFER_OUT_ACCOUNT_TRANSFER,TRANSFER_OUT_PAYMENTS_TO_PEOPLE,LOAN_PAYMENTS,BANK_FEES_INTEREST_CHARGED,BANK_FEES_CHARGES,ENTERTAINMENT_STREAMING,ENTERTAINMENT_MOVIES_AND_EVENTS,ENTERTAINMENT_GAMES_AND_HOBBIES,FOOD_AND_DRINK_GROCERIES,FOOD_AND_DRINK_DINING_OUT,FOOD_AND_DRINK_COFFEE,FOOD_AND_DRINK_DELIVERY,GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES,GENERAL_MERCHANDISE_ELECTRONICS,GENERAL_MERCHANDISE_GIFTS,GENERAL_MERCHANDISE_GENERAL_SHOPPING,HOME_IMPROVEMENT,MEDICAL_PHARMACY,MEDICAL_CARE,PERSONAL_CARE_GYMS_AND_FITNESS,PERSONAL_CARE_HAIR_AND_BEAUTY,GENERAL_SERVICES_INSURANCE,GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS,GENERAL_SERVICES_PETS,GENERAL_SERVICES_OTHER_SERVICES,GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES,GOVERNMENT_AND_NON_PROFIT_DONATIONS,TRANSPORTATION_PUBLIC_TRANSIT,TRANSPORTATION_GAS,TRANSPORTATION_PARKING_AND_TOLLS,TRANSPORTATION_TAXIS_AND_RIDE_SHARES,TRANSPORTATION_BIKES_AND_SCOOTERS,TRANSPORTATION_CAR_UPKEEP,TRAVEL,RENT_AND_UTILITIES_HOUSING_BILLS,RENT_AND_UTILITIES_PHONE" doc:"Assignable category key, or empty for no category"`
}

type ReceiptProvenance struct {
	Producer  string `json:"producer"`
	Version   string `json:"version"`
	Simulated bool   `json:"simulated"`
}

type ReceiptExtraction struct {
	Details     ReceiptDetails    `json:"details"`
	Provenance  ReceiptProvenance `json:"provenance"`
	Confidence  *float64          `json:"confidence"`
	Diagnostics []string          `json:"diagnostics"`
}

type ReceiptProblem struct {
	Code              string `json:"code"`
	Message           string `json:"message"`
	Retryable         bool   `json:"retryable"`
	RetryAfterSeconds int    `json:"retryAfterSeconds,omitempty"`
}

type Receipt struct {
	ID                     string             `json:"id"`
	TransactionID          string             `json:"transactionId"`
	Filename               string             `json:"filename"`
	MediaType              string             `json:"mediaType"`
	Size                   int64              `json:"size"`
	Digest                 string             `json:"digest"`
	CreatedAt              string             `json:"createdAt"`
	Revision               int64              `json:"revision"`
	Status                 string             `json:"status"`
	ExtractionStartedAt    int64              `json:"extractionStartedAt,omitempty"`
	Extraction             *ReceiptExtraction `json:"extraction,omitempty"`
	Draft                  *ReceiptDetails    `json:"draft,omitempty"`
	Confirmed              *ReceiptDetails    `json:"confirmed,omitempty"`
	DraftProvenance        *ReceiptProvenance `json:"draftProvenance,omitempty"`
	ConfirmedProvenance    *ReceiptProvenance `json:"confirmedProvenance,omitempty"`
	Problem                *ReceiptProblem    `json:"problem,omitempty"`
	TransactionFingerprint string             `json:"transactionFingerprint"`
	Stale                  bool               `json:"stale"`
}

// ReceiptImage never participates in model serialization or receipt list reads.
type ReceiptImage struct {
	Bytes     []byte
	MediaType string
	Digest    string
}

func ValidateReceiptDetails(d ReceiptDetails) error {
	if len(d.Merchant) > 200 || len(d.Items) > 200 {
		return fmt.Errorf("receipt has too many items or an overlong merchant")
	}
	if d.Date != "" {
		if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
			return fmt.Errorf("receipt date must be YYYY-MM-DD")
		}
	}
	if d.Currency != "" && d.Currency != "USD" {
		return fmt.Errorf("only USD receipt details are supported")
	}
	validMoney := func(value *int64) bool { return value == nil || (*value >= 0 && *value <= 1_000_000_000_000) }
	for _, value := range []*int64{d.TotalCents, d.SubtotalCents, d.TaxCents, d.TipCents, d.DiscountCents} {
		if !validMoney(value) {
			return fmt.Errorf("receipt amounts must be nonnegative USD cents")
		}
	}
	for i := range d.Items {
		item := &d.Items[i]
		// An item category is an assignable category key or empty. Input is
		// trimmed once here so a stored value is always the verbatim key;
		// membership after the trim is exact, with no alias or case folding.
		item.Category = strings.TrimSpace(item.Category)
		if len(item.Description) > 300 || strings.TrimSpace(item.Description) == "" || (item.Category != "" && !AssignableCategory(item.Category)) {
			return fmt.Errorf("receipt items require a description of at most 300 characters and an assignable category key or no category")
		}
		if item.Quantity != nil && (math.IsNaN(*item.Quantity) || math.IsInf(*item.Quantity, 0) || *item.Quantity <= 0 || *item.Quantity > 1e9) {
			return fmt.Errorf("item quantity must be finite and positive")
		}
		if !validMoney(item.UnitPriceCents) || !validMoney(item.TotalCents) {
			return fmt.Errorf("item amounts must be nonnegative USD cents")
		}
	}
	return nil
}
