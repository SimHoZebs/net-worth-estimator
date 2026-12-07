package types

// Wire shapes for projection responses. Internal ProjectionRow and
// TransactionEvent values stay exact (evaluations read them); these types
// are built fresh at the response boundary with cent-rounded amounts and
// carry no execution-only fields. JSON keys and nesting are identical to
// the internal shapes they replace.

// TransactionAccountDeltaWire is one wire account delta.
type TransactionAccountDeltaWire struct {
	AccountID string  `json:"accountId"`
	Delta     float64 `json:"delta"`
}

// TransactionEventWire is the public transaction event. Amounts are rounded
// to cents; derived amounts (fulfillment, funding-gap evidence) are computed
// from the rounded parts so displayed identities hold to the cent.
type TransactionEventWire struct {
	Date               IsoDate                       `json:"date"`
	Sequence           int                           `json:"sequence"`
	Origin             TransactionOrigin             `json:"origin"`
	RequestedAmount    float64                       `json:"requestedAmount"`
	RealizedAmount     float64                       `json:"realizedAmount"`
	AccountDeltas      []TransactionAccountDeltaWire `json:"accountDeltas"`
	BindingConstraints []JsonValue                   `json:"bindingConstraints,omitempty"`
	AvailableAmount    *float64                      `json:"availableAmount,omitempty"`
	Fulfillment        *TransactionFulfillment       `json:"fulfillment,omitempty"`
	FundingGap         *FundingGapEvidence           `json:"fundingGap,omitempty"`
}

// AccountSnapshotWire is one wire account snapshot.
type AccountSnapshotWire struct {
	AccountID string  `json:"accountId"`
	Balance   float64 `json:"balance"`
}

// ProjectionRowWire is one public timeline row with cent-rounded amounts.
type ProjectionRowWire struct {
	Date                   IsoDate               `json:"date"`
	IsHistorical           bool                  `json:"isHistorical"`
	NetWorth               float64               `json:"netWorth"`
	AccountSnapshots       []AccountSnapshotWire `json:"accountSnapshots"`
	ExternalInflowAmount   float64               `json:"externalInflowAmount"`
	ExternalOutflowAmount  float64               `json:"externalOutflowAmount"`
	InternalTransferAmount float64               `json:"internalTransferAmount"`
}
