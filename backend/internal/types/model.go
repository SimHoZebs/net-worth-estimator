// Package types holds canonical wire and domain types used by the backend.
// JSON fields and shapes are part of the API contract; account bounds use
// finite NoFloor and NoCeiling sentinels.
package types

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/danielgtaylor/huma/v2"
)

// IsoDate is a "YYYY-MM-DD" UTC calendar date.
type IsoDate = string

const (
	EvaluationTypeFinancialIndependence  = "financialIndependence"
	EvaluationTypeNetWorthThreshold      = "netWorthThreshold"
	EvaluationTypeAccountBalance         = "accountBalance"
	EvaluationTypeTransactionFulfillment = "transactionFulfillment"
	EvaluationTypeCycleFulfillment       = "cycleFulfillment"
)

// EvaluationTypeOrder controls evaluation type ordering; table arrays
// preserve ingestion order within each type.
var EvaluationTypeOrder = []string{
	EvaluationTypeFinancialIndependence,
	EvaluationTypeNetWorthThreshold,
	EvaluationTypeAccountBalance,
	EvaluationTypeTransactionFulfillment,
	EvaluationTypeCycleFulfillment,
}

// JsonValue represents arbitrary JSON values in wire payloads.
type JsonValue = any

// Account bound sentinels: the canonical representation uses finite sentinel
// values, never null or IEEE infinity.
const (
	NoFloor   = -10_000_000_000_000.0
	NoCeiling = 10_000_000_000_000.0
)

// AccountKind states what an account holds. It is authored in the accounts
// file rather than inferred from a balance sign, so an account that happens to
// hold zero still declares what it is and totals can group by it.
type AccountKind string

const (
	AccountKindCash       AccountKind = "cash"
	AccountKindInvestment AccountKind = "investment"
	AccountKindDebt       AccountKind = "debt"
	AccountKindCreditCard AccountKind = "credit_card"
	AccountKindProperty   AccountKind = "property"
)

var accountKinds = []AccountKind{
	AccountKindCash,
	AccountKindInvestment,
	AccountKindDebt,
	AccountKindCreditCard,
	AccountKindProperty,
}

var accountKindSet = func() map[AccountKind]struct{} {
	set := make(map[AccountKind]struct{}, len(accountKinds))
	for _, kind := range accountKinds {
		set[kind] = struct{}{}
	}
	return set
}()

func (k AccountKind) Valid() bool {
	_, ok := accountKindSet[k]
	return ok
}

// DisplayBasis selects which bank evidence figure is the owner-facing
// current balance. Available is the bank-reported available figure;
// posted is the posted (observed) balance. It never changes the modeled
// balance, which stays the net-worth and projection authority.
type DisplayBasis string

const (
	DisplayBasisAvailable DisplayBasis = "available"
	DisplayBasisPosted    DisplayBasis = "posted"
)

func (b DisplayBasis) Valid() bool {
	return b == DisplayBasisAvailable || b == DisplayBasisPosted
}

// NormalizeDisplayBasis maps an absent or unknown basis to available,
// the default owner-facing figure.
func NormalizeDisplayBasis(b DisplayBasis) DisplayBasis {
	if !b.Valid() {
		return DisplayBasisAvailable
	}
	return b
}

// Closing-day provenance values. Owner means the owner set or cleared the
// day through the account editor; detected means closing-day detection
// filled an unknown day. NULL (nil) means the day was never set.
const (
	ClosingDaySourceOwner    = "owner"
	ClosingDaySourceDetected = "detected"
)

// Kind provenance values. Owner means the owner chose the kind (manual
// creation, an editor change to a different kind, a classification revert,
// or a supersede that carried a manual account's profile); system means
// sync provisioning classified the account automatically. NULL (nil) means
// the row predates kind provenance.
const (
	KindSourceOwner  = "owner"
	KindSourceSystem = "system"
)

type Account struct {
	Display    *AccountDisplay `json:"display,omitempty"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Kind       AccountKind     `json:"kind" enum:"cash,investment,debt,credit_card,property"`
	MinBalance *float64        `json:"minBalance"` // nil = NoFloor sentinel on the wire
	MaxBalance *float64        `json:"maxBalance"` // nil = NoCeiling sentinel on the wire
	Color      *string         `json:"color"`
	Enabled    bool            `json:"enabled"`
	// DisplayBasis chooses the owner-facing current balance: available
	// (default) or posted. It is owner config, never bank evidence.
	DisplayBasis DisplayBasis `json:"displayBasis,omitempty" enum:"available,posted"`
	// StatementClosingDay is the authoritative day this card's statement
	// closes, 1..31, independent of optional payment terms. Day 31 means the
	// last day of a shorter month. nil means the closing day is unknown and
	// no statement cadence can be derived. Only credit_card accounts may
	// carry a value.
	StatementClosingDay *int `json:"statementClosingDay"`
	// StatementClosingDaySource is the provenance of the closing day: owner
	// when the owner set or cleared it, detected when closing-day detection
	// filled an unknown day, nil when never set. It is read-only to clients;
	// the server sets it on every account write. Only credit_card accounts
	// may carry a value; detected requires a day.
	StatementClosingDaySource *string `json:"statementClosingDaySource"`
	// KindSource is the provenance of Kind: owner when the owner chose the
	// kind, system when sync provisioning classified the account
	// automatically, nil for rows that predate kind provenance. It is
	// read-only to clients; the server sets it on every account write.
	KindSource *string `json:"kindSource"`
}

func (a *Account) MinBalanceValue() float64 {
	if a.MinBalance == nil {
		return NoFloor
	}
	return *a.MinBalance
}

func (a *Account) MaxBalanceValue() float64 {
	if a.MaxBalance == nil {
		return NoCeiling
	}
	return *a.MaxBalance
}

type Checkpoint struct {
	AccountID string  `json:"AccountId"`
	Balance   float64 `json:"Balance"`
	// AvailableBalance is bank-reported available cash or available credit.
	// Nil means unknown, not zero. It is evidence, never the net-worth
	// balance.
	AvailableBalance *float64 `json:"availableBalance,omitempty"`
	// Source names the row author: "user" for owner-authored rows,
	// "banksync" for bank-reported rows. Authorship never changes after
	// creation.
	Source string `json:"source,omitempty"`
	// ObservedAt is the required exact Unix instant the balance became that
	// amount. It is the sole temporal key: there is no canonical Date, no
	// zero sentinel, and no precision mode. Display days group by this
	// instant only at presentation boundaries.
	ObservedAt int64 `json:"observedAt"`
}

type Frequency string

const (
	FrequencyDaily     Frequency = "daily"
	FrequencyWeekly    Frequency = "weekly"
	FrequencyMonthly   Frequency = "monthly"
	FrequencyQuarterly Frequency = "quarterly"
	FrequencyAnnual    Frequency = "annual"
)

// RecurrenceUnit names the calendar rhythm a schedule repeats on. It is the
// Google-lite recurrence shape: day, week, month, and year only.
type RecurrenceUnit string

const (
	RecurrenceDay   RecurrenceUnit = "day"
	RecurrenceWeek  RecurrenceUnit = "week"
	RecurrenceMonth RecurrenceUnit = "month"
	RecurrenceYear  RecurrenceUnit = "year"
)

// Monthly recurrence modes: byDate repeats on the clamped start day-of-month;
// byNthWeekday repeats on the start date's weekday ordinal (or the last such
// weekday when the start date falls in the final week of its month).
const (
	RecurrenceMonthlyByDate       = "byDate"
	RecurrenceMonthlyByNthWeekday = "byNthWeekday"
)

// Recurrence describes when a schedule repeats. Interval is the number of
// units between occurrences (1..99). Weekdays holds Sunday-first weekdays
// (0=Sunday..6=Saturday) for weekly schedules only. MonthlyMode selects the
// monthly interpretation for monthly schedules only.
type Recurrence struct {
	Unit        RecurrenceUnit `json:"unit" enum:"day,week,month,year"`
	Interval    int            `json:"interval"`
	Weekdays    []int          `json:"weekdays,omitempty"`
	MonthlyMode string         `json:"monthlyMode,omitempty" enum:"byDate,byNthWeekday"`
}

// AmountInputSource is the discriminator of one amount input binding. Only
// these two exact values are valid; a missing or unknown source is rejected at
// every boundary instead of being silently treated as a provider.
type AmountInputSource string

const (
	AmountInputSourceLiteral  AmountInputSource = "literal"
	AmountInputSourceProvider AmountInputSource = "provider"
)

// AmountInputBinding is a discriminated union. A literal carries only
// {source,value}; a provider carries only {source,provider,arguments}, where
// arguments is always an object (possibly empty). Fields from the other
// variant and unknown fields are rejected on unmarshalling.
type AmountInputBinding struct {
	Source    AmountInputSource `json:"source"`
	Value     JsonValue         `json:"value,omitempty"`
	Provider  string            `json:"provider,omitempty"`
	Arguments map[string]any    `json:"arguments,omitempty"`
}

func (b *AmountInputBinding) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for key := range raw {
		switch key {
		case "source", "value", "provider", "arguments":
		default:
			return fmt.Errorf("unknown amount input field %q", key)
		}
	}
	sourceData, ok := raw["source"]
	if !ok {
		return fmt.Errorf("amount input requires a source")
	}
	var source AmountInputSource
	if err := json.Unmarshal(sourceData, &source); err != nil {
		return fmt.Errorf("amount input source must be a string: %w", err)
	}
	switch source {
	case AmountInputSourceLiteral:
		if _, ok := raw["provider"]; ok {
			return fmt.Errorf("literal amount input cannot carry a provider")
		}
		if _, ok := raw["arguments"]; ok {
			return fmt.Errorf("literal amount input cannot carry arguments")
		}
		valueData, ok := raw["value"]
		if !ok {
			return fmt.Errorf("literal amount input requires a value")
		}
		var value JsonValue
		if err := json.Unmarshal(valueData, &value); err != nil {
			return err
		}
		number, ok := value.(float64)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Errorf("literal amount input must be a finite number")
		}
		b.Source, b.Value = source, value
		b.Provider, b.Arguments = "", nil
	case AmountInputSourceProvider:
		if _, ok := raw["value"]; ok {
			return fmt.Errorf("provider amount input cannot carry a value")
		}
		providerData, ok := raw["provider"]
		if !ok {
			return fmt.Errorf("provider amount input requires a provider")
		}
		var provider string
		if err := json.Unmarshal(providerData, &provider); err != nil {
			return fmt.Errorf("amount input provider must be a string: %w", err)
		}
		if provider == "" {
			return fmt.Errorf("provider amount input requires a non-empty provider")
		}
		argumentsData, ok := raw["arguments"]
		if !ok {
			return fmt.Errorf("provider amount input requires arguments")
		}
		arguments := map[string]any{}
		if err := json.Unmarshal(argumentsData, &arguments); err != nil {
			return fmt.Errorf("amount input arguments must be an object: %w", err)
		}
		if arguments == nil {
			return fmt.Errorf("amount input arguments must be an object")
		}
		b.Source, b.Provider, b.Arguments = source, provider, arguments
		b.Value = nil
	default:
		return fmt.Errorf("unknown amount input source %q", source)
	}
	return nil
}

// Validate checks the same union rules for bindings built in Go rather than
// decoded from JSON. It is used by descriptor validation and resolution so a
// malformed binding cannot bypass the HTTP and import boundaries.
func (b AmountInputBinding) Validate() error {
	switch b.Source {
	case AmountInputSourceLiteral:
		if b.Provider != "" || b.Arguments != nil {
			return fmt.Errorf("literal amount input cannot carry a provider or arguments")
		}
		value, ok := b.Value.(float64)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("literal amount input must be a finite number")
		}
		return nil
	case AmountInputSourceProvider:
		if b.Value != nil {
			return fmt.Errorf("provider amount input cannot carry a value")
		}
		if b.Provider == "" {
			return fmt.Errorf("provider amount input requires a non-empty provider")
		}
		return nil
	default:
		return fmt.Errorf("unknown amount input source %q", b.Source)
	}
}

// TransformSchema replaces the flat struct schema with the exact wire union,
// so Huma validation and the generated OpenAPI models reject mixed or missing
// variant fields at the same boundaries as UnmarshalJSON.
func (AmountInputBinding) TransformSchema(_ huma.Registry, _ *huma.Schema) *huma.Schema {
	literalSource := string(AmountInputSourceLiteral)
	providerSource := string(AmountInputSourceProvider)
	return &huma.Schema{
		Description: "A literal number or a provider binding with arguments.",
		OneOf: []*huma.Schema{
			{
				Type:                 huma.TypeObject,
				Required:             []string{"source", "value"},
				AdditionalProperties: false,
				Properties: map[string]*huma.Schema{
					"source": {Type: huma.TypeString, Enum: []any{literalSource}},
					"value":  {Type: huma.TypeNumber},
				},
			},
			{
				Type:                 huma.TypeObject,
				Required:             []string{"source", "provider", "arguments"},
				AdditionalProperties: false,
				Properties: map[string]*huma.Schema{
					"source":    {Type: huma.TypeString, Enum: []any{providerSource}},
					"provider":  {Type: huma.TypeString},
					"arguments": {Type: huma.TypeObject, AdditionalProperties: &huma.Schema{}},
				},
			},
		},
	}
}

// MarshalJSON emits the exact discriminated-union shape: literal bindings
// carry only {source,value}; provider bindings always carry arguments (even
// empty), preserving the wire contract.
func (b AmountInputBinding) MarshalJSON() ([]byte, error) {
	if b.Source == AmountInputSourceProvider {
		arguments := b.Arguments
		if arguments == nil {
			arguments = map[string]any{}
		}
		return json.Marshal(struct {
			Source    AmountInputSource `json:"source"`
			Provider  string            `json:"provider"`
			Arguments map[string]any    `json:"arguments"`
		}{b.Source, b.Provider, arguments})
	}
	return json.Marshal(struct {
		Source AmountInputSource `json:"source"`
		Value  JsonValue         `json:"value"`
	}{b.Source, b.Value})
}

type TransactionAmountResolution struct {
	Resolver string                        `json:"resolver"`
	Config   map[string]any                `json:"config"`
	Inputs   map[string]AmountInputBinding `json:"inputs"`
}

type TransactionClaim struct {
	// ScheduleID names the schedule whose occurrence this
	// transaction records. Always paired with OccurrenceDate; both are set
	// manually, never inferred.
	ScheduleID string `json:"scheduleId"`
	// OccurrenceDate is the scheduled occurrence this transaction replaces.
	// It is independent of posted and transaction times, so an early or
	// late actual can still claim its occurrence.
	OccurrenceDate IsoDate `json:"occurrenceDate"`
}

// Transaction is a single transaction with two times: transaction time is the
// canonical occurred and display time, while positive posted time is when a
// non-owner-authored bank movement applies to balances and projections. Both
// are Unix seconds. Owner-authored rows, including an empty source, remain
// transaction-time ordered with posted time as fallback; pending bank rows
// without a posted time also use transaction time. Claiming a pending bank hold
// keeps it pending and only enables it so it participates; the normal
// same-key settlement fills the real posted time. Transactions
// never repeat; repetition is owned by Schedule, which expands into occurrences at projection time. A
// transaction with a Claim is an actual recorded against one scheduled
// occurrence of its rule. Destinations is genuinely nullable: nil means
// the external counterparty receives the money, which is distinct from an
// empty list.
type Transaction struct {
	ID              string                      `json:"id"`
	Name            string                      `json:"name"`
	SourceAccountID *string                     `json:"sourceAccountId"`
	Destinations    []string                    `json:"destinations" nullable:"true"`
	Amount          TransactionAmountResolution `json:"amount"`
	PostedTime      int64                       `json:"postedTime"`
	TransactionTime int64                       `json:"transactionTime"`
	Claim           *TransactionClaim           `json:"claim,omitempty"`
	Enabled         bool                        `json:"enabled"`
	// Pending is bank lifecycle metadata, independent of identity and Enabled.
	// The sync sets it on arrival; the owner may clear it to settle the hold.
	Pending bool `json:"pending,omitempty"`
	// Source names the row author: "user" for owner-authored rows,
	// "banksync" for bank-reported rows. Authorship never changes after
	// creation. The sync may touch pending and void rows, plus settled
	// bank-owned correction fields, but otherwise leaves settled rows
	// alone. Owner writes may touch any row including pending and void rows.
	Source string `json:"source,omitempty"`
	// ExecutionOrder breaks equal-time ties independently of identity and display
	// position. The store assigns it on create and preserves it on owner updates.
	ExecutionOrder int64 `json:"executionOrder,omitempty"`
	// Void marks a bank authorization that vanished without settling. Only
	// the sync sets it through void-marking; model writes never create void
	// rows. The owner may clear it to restore the hold as settled.
	Void bool `json:"void,omitempty"`
}

// Schedule owns repetition. Its transaction fields are the template
// expanded into one occurrence per scheduled date; its schedule fields say
// when. Rules never move money themselves; expansion at projection time
// produces occurrences that execute exactly like transactions. Rate behavior
// (occurrence-rate, growth-factor, volatility) lives in the amount inputs,
// the same descriptors one-time transactions use; the rule contributes only
// schedule context (frequency divisor, start date). Destinations follows
// the transaction rule: nil is the external counterparty.
type Schedule struct {
	ID              string                      `json:"id"`
	Name            string                      `json:"name"`
	SourceAccountID *string                     `json:"sourceAccountId"`
	Destinations    []string                    `json:"destinations" nullable:"true"`
	Amount          TransactionAmountResolution `json:"amount"`
	Recurrence      Recurrence                  `json:"recurrence"`
	StartDate       IsoDate                     `json:"startDate"`
	EndDate         *IsoDate                    `json:"endDate"`
	AnnualCap       *float64                    `json:"annualCap"`
	Priority        int                         `json:"priority"`
	Enabled         bool                        `json:"enabled"`
}

// FinancialModel is the complete collection of financial rows.
type FinancialModel struct {
	SourcePath       string            `json:"sourcePath"`
	Accounts         []Account         `json:"accounts"`
	Checkpoints      []Checkpoint      `json:"checkpoints"`
	Evaluations      EvaluationTables  `json:"evaluations"`
	Transactions     []Transaction     `json:"transactions"`
	Schedules        []Schedule        `json:"schedules"`
	PaymentTerms     []PaymentTerms    `json:"paymentTerms"`
	PlannedPurchases []PlannedPurchase `json:"plannedPurchases,omitempty"`
}

// MarshalJSON encodes every list field as [] rather than null: the wire
// contract marks these arrays non-nullable, and a nil slice would
// otherwise emit null (for example a loaded model with no payment terms).
func (m FinancialModel) MarshalJSON() ([]byte, error) {
	type financialModelWire FinancialModel
	wire := financialModelWire(m)
	if wire.Accounts == nil {
		wire.Accounts = []Account{}
	}
	if wire.Checkpoints == nil {
		wire.Checkpoints = []Checkpoint{}
	}
	if wire.Transactions == nil {
		wire.Transactions = []Transaction{}
	}
	if wire.Schedules == nil {
		wire.Schedules = []Schedule{}
	}
	if wire.PaymentTerms == nil {
		wire.PaymentTerms = []PaymentTerms{}
	}
	return json.Marshal(wire)
}

// PaymentTerms is mechanism config linked to one debt account. Accounts
// stay values only (balances, bounds, kind); terms carry the payment
// schedule: minimums, monthly due anchor, and the revolving statement anchor
// for cards. Terms never move money themselves; transactions remain the only
// transaction mechanism. The effective minimum combines MinimumFixed with
// MinimumPercent of the balance magnitude when set; the balance basis is
// resolved where terms are applied.
type PaymentTerms struct {
	AccountID      string   `json:"accountId"`
	MinimumFixed   float64  `json:"minimumFixed"`
	MinimumPercent *float64 `json:"minimumPercent,omitempty"`
	DueDay         int      `json:"dueDay"`
}

// ModelOverrides carries hypothetical additions, disables, and modified copies
// on top of saved state. A modified row is represented as a disable plus an
// addition with the same identity. The simulator overlays this set in a branch
// without mutating saved rows. Promote applies it as sequential row writes.
type ModelOverrides struct {
	AddedAccounts          []Account     `json:"addedAccounts"`
	AddedTransactions      []Transaction `json:"addedTransactions"`
	AddedRules             []Schedule    `json:"addedSchedules"`
	DisabledAccountIDs     []string      `json:"disabledAccountIds"`
	DisabledTransactionIDs []string      `json:"disabledTransactionIds"`
	DisabledScheduleIDs    []string      `json:"disabledScheduleIds"`
}

// MarshalJSON encodes every list field as [] rather than null, matching
// the non-nullable array contract.
func (o ModelOverrides) MarshalJSON() ([]byte, error) {
	type modelOverridesWire ModelOverrides
	wire := modelOverridesWire(o)
	if wire.AddedAccounts == nil {
		wire.AddedAccounts = []Account{}
	}
	if wire.AddedTransactions == nil {
		wire.AddedTransactions = []Transaction{}
	}
	if wire.AddedRules == nil {
		wire.AddedRules = []Schedule{}
	}
	if wire.DisabledAccountIDs == nil {
		wire.DisabledAccountIDs = []string{}
	}
	if wire.DisabledTransactionIDs == nil {
		wire.DisabledTransactionIDs = []string{}
	}
	if wire.DisabledScheduleIDs == nil {
		wire.DisabledScheduleIDs = []string{}
	}
	return json.Marshal(wire)
}

func EmptyModelOverrides() ModelOverrides {
	return ModelOverrides{
		AddedAccounts:          []Account{},
		AddedTransactions:      []Transaction{},
		AddedRules:             []Schedule{},
		DisabledAccountIDs:     []string{},
		DisabledTransactionIDs: []string{},
		DisabledScheduleIDs:    []string{},
	}
}

// ApplyModelOverrides builds the effective model without mutating the
// canonical input.
func ApplyModelOverrides(model FinancialModel, overrides ModelOverrides) FinancialModel {
	disabledAccounts := make(map[string]bool, len(overrides.DisabledAccountIDs))
	for _, id := range overrides.DisabledAccountIDs {
		disabledAccounts[id] = true
	}
	disabledTransactions := make(map[string]bool, len(overrides.DisabledTransactionIDs))
	for _, id := range overrides.DisabledTransactionIDs {
		disabledTransactions[id] = true
	}
	disabledRules := make(map[string]bool, len(overrides.DisabledScheduleIDs))
	for _, id := range overrides.DisabledScheduleIDs {
		disabledRules[id] = true
	}
	accounts := make([]Account, 0, len(model.Accounts)+len(overrides.AddedAccounts))
	for _, account := range model.Accounts {
		if !disabledAccounts[account.ID] {
			accounts = append(accounts, account)
		}
	}
	accounts = append(accounts, overrides.AddedAccounts...)
	accountIDSet := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		accountIDSet[account.ID] = true
	}
	checkpoints := make([]Checkpoint, 0, len(model.Checkpoints))
	for _, checkpoint := range model.Checkpoints {
		if accountIDSet[checkpoint.AccountID] {
			checkpoints = append(checkpoints, checkpoint)
		}
	}
	transactions := make([]Transaction, 0, len(model.Transactions)+len(overrides.AddedTransactions))
	for _, transaction := range model.Transactions {
		if !disabledTransactions[transaction.ID] {
			transactions = append(transactions, transaction)
		}
	}
	transactions = append(transactions, overrides.AddedTransactions...)
	rules := make([]Schedule, 0, len(model.Schedules)+len(overrides.AddedRules))
	for _, rule := range model.Schedules {
		if !disabledRules[rule.ID] {
			rules = append(rules, rule)
		}
	}
	rules = append(rules, overrides.AddedRules...)
	return FinancialModel{
		SourcePath:       model.SourcePath,
		Accounts:         accounts,
		Checkpoints:      checkpoints,
		Evaluations:      model.Evaluations,
		Transactions:     transactions,
		Schedules:        rules,
		PaymentTerms:     model.PaymentTerms,
		PlannedPurchases: model.PlannedPurchases,
	}
}

// AccountKinds returns every kind an account may declare, in display order.
func AccountKinds() []AccountKind {
	return accountKinds
}
