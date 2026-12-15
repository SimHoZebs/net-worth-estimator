package types

import (
	"encoding/json"
	"strings"
)

// AccountDisplay identifies one visible account backed by model accounts.
// Its identity is the primary backing account ID, never an extra balance.
type AccountDisplay struct {
	Name               string             `json:"name"`
	Components         []AccountComponent `json:"components"`
	InterestScheduleID string             `json:"interestScheduleId"`
	PaymentScheduleID  string             `json:"paymentScheduleId"`
}

// MarshalJSON encodes components as [] rather than null.
func (d AccountDisplay) MarshalJSON() ([]byte, error) {
	type accountDisplayWire AccountDisplay
	wire := accountDisplayWire(d)
	if wire.Components == nil {
		wire.Components = []AccountComponent{}
	}
	return json.Marshal(wire)
}

// AccountComponent is one backing account in a visible account.
type AccountComponent struct {
	AccountID string `json:"accountId"`
	Role      string `json:"role"`
}

// PassthroughDisplay builds the stored display for an ordinary account:
// a single self component with the primary role and empty rule IDs.
func PassthroughDisplay(accountID, name string) *AccountDisplay {
	return &AccountDisplay{
		Name:               name,
		Components:         []AccountComponent{{AccountID: accountID, Role: "primary"}},
		InterestScheduleID: "",
		PaymentScheduleID:  "",
	}
}

// IsPassthroughDisplay reports whether display is the passthrough shape
// owned by ownerID: a single self component with the primary role,
// empty rule IDs, and a non-empty name.
func IsPassthroughDisplay(display *AccountDisplay, ownerID string) bool {
	if display == nil || len(display.Components) != 1 {
		return false
	}
	if display.InterestScheduleID != "" || display.PaymentScheduleID != "" {
		return false
	}
	component := display.Components[0]
	if component.AccountID != ownerID || component.Role != "primary" {
		return false
	}
	return len(strings.TrimSpace(display.Name)) > 0
}

// LoanTerms owns the account pair, observations, and recurrence rules.
type LoanTerms struct {
	Name              string    `json:"name" minLength:"1" maxLength:"100"`
	Principal         float64   `json:"principal" minimum:"0" maximum:"10000000000"`
	AccruedInterest   float64   `json:"accruedInterest" minimum:"0" maximum:"10000000000"`
	ObservedAt        int64     `json:"observedAt" minimum:"1"`
	RecordBalances    bool      `json:"recordBalances" doc:"On update, record principal and interest observations at observedAt only when true"`
	AnnualRate        float64   `json:"annualRate" minimum:"0" maximum:"1"`
	InterestFrequency Frequency `json:"interestFrequency" enum:"daily,weekly,monthly,quarterly,annual"`
	InterestStartDate IsoDate   `json:"interestStartDate"`
	Payment           float64   `json:"payment" minimum:"0" maximum:"10000000000"`
	PaymentFrequency  Frequency `json:"paymentFrequency" enum:"daily,weekly,monthly,quarterly,annual"`
	PaymentStartDate  IsoDate   `json:"paymentStartDate"`
	FundingAccountID  string    `json:"fundingAccountId" doc:"Empty means dormant: the payment rule carries no source until funding is set"`
	Enabled           bool      `json:"enabled"`
}

// ServedLoanTerms is the loan editor's read model, computed from the
// stored principal, interest, and payment rules on every account read.
// Frequencies are absent when the stored recurrence cannot be expressed
// as a loan frequency, so the editor shows an explicit notice instead of
// inventing one. Response metadata only, never stored.
type ServedLoanTerms struct {
	AnnualRate        float64    `json:"annualRate" doc:"Annual interest rate as a fraction, from the stored interest rule"`
	Payment           float64    `json:"payment" doc:"Fixed payment amount from the stored payment rule"`
	InterestFrequency *Frequency `json:"interestFrequency,omitempty" enum:"daily,weekly,monthly,quarterly,annual" doc:"Interest frequency when the stored recurrence expresses one; absent when it cannot"`
	InterestStartDate IsoDate    `json:"interestStartDate" doc:"First interest charge date from the stored interest rule"`
	PaymentFrequency  *Frequency `json:"paymentFrequency,omitempty" enum:"daily,weekly,monthly,quarterly,annual" doc:"Payment frequency when the stored recurrence expresses one; absent when it cannot"`
	PaymentStartDate  IsoDate    `json:"paymentStartDate" doc:"First payment date from the stored payment rule"`
	FundingAccountID  string     `json:"fundingAccountId" doc:"Payment rule source account; empty when dormant"`
}

type LoanBundle struct {
	Accounts    []Account
	Checkpoints []Checkpoint
	Schedules   []Schedule
}
