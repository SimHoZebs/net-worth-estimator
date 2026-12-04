package types

// PatternToExistingSchedulePreview describes how one confirmed recurring pattern
// would claim occurrences of an existing schedule. Claimable is false with a
// plain-language reason when the pattern cannot be added yet. Reason is
// present only when Claimable is false; Assignments is always an array,
// never null. When claimable, ScheduleStartDate carries the schedule start
// linking would persist (moved back whole recurrence periods when a recorded
// movement predates it) with ScheduleStartDateMoved set when it differs from
// the stored start; ScheduleEndDate carries the persisted end (nil when the
// rule has no end) with ScheduleEndDateMoved set when linking extends it.
// Conflict is set when Claimable is false because another source already has
// payments linked to this schedule; the add endpoint maps it to HTTP 409.
type PatternToExistingSchedulePreview struct {
	PatternPreviewHeader
	ScheduleID             string              `json:"scheduleId"`
	ScheduleName           string              `json:"scheduleName"`
	Claimable              bool                `json:"claimable"`
	Reason                 string              `json:"reason,omitempty"`
	Conflict               bool                `json:"conflict,omitempty"`
	Assignments            []PatternOccurrence `json:"assignments"`
	ScheduleStartDate      string              `json:"scheduleStartDate,omitempty"`
	ScheduleStartDateMoved bool                `json:"scheduleStartDateMoved,omitempty"`
	ScheduleEndDate        *string             `json:"scheduleEndDate,omitempty"`
	ScheduleEndDateMoved   bool                `json:"scheduleEndDateMoved,omitempty"`
}

// TransactionClaimUpdate sets one transaction's occurrence claim. The schedule and date
// must name a real scheduled occurrence; validation rejects anything else.
type TransactionClaimUpdate struct {
	TransactionID string           `json:"transactionId"`
	Claim         TransactionClaim `json:"claim"`
}

// PatternScheduleAdjustment describes a partial schedule update applied in
// the same write as pattern occurrence claims. Only moved fields are written;
// every other schedule column is left untouched. ExpectStart/ExpectEnd are
// the preview-basis values re-checked inside the write transaction, and
// OccurrenceIDs names this pattern's transactions excluded from the
// schedule-claimed conflict re-check.
type PatternScheduleAdjustment struct {
	RuleID        string
	StartDate     *string
	EndDate       *string
	SetEnd        bool
	ExpectStart   string
	ExpectEnd     *string
	OccurrenceIDs []string
}
