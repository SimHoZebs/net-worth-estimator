package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/modelstate"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type accountBody struct {
	ID         *string           `json:"id,omitempty"`
	Name       string            `json:"name"`
	Kind       types.AccountKind `json:"kind" enum:"cash,investment,debt,credit_card,property"`
	MinBalance *float64          `json:"minBalance,omitempty"`
	MaxBalance *float64          `json:"maxBalance,omitempty"`
	Color      *string           `json:"color,omitempty"`
	Enabled    bool              `json:"enabled"`
	// DisplayBasis chooses the owner-facing current balance: available
	// (the default) or posted. It never changes the modeled balance.
	DisplayBasis types.DisplayBasis `json:"displayBasis,omitempty" enum:"available,posted"`
	// StatementClosingDay is this card's authoritative closing day, 1..31.
	// Omitted keeps the stored day; explicit null clears it back to unknown;
	// a number sets it. Only credit cards may carry a value.
	StatementClosingDay closingDayUpdate `json:"statementClosingDay,omitempty"`
	// Balance with ObservedAt records the opening (create) or moved (update)
	// balance observation atomically with the account write, so callers
	// never sequence a second checkpoint request. Omitted balance leaves
	// balance history untouched.
	Balance *float64 `json:"balance,omitempty"`
	// ObservedAt is the required exact Unix instant of Balance. Required
	// with Balance; there is no date fallback.
	ObservedAt *int64 `json:"observedAt,omitempty"`
	// Source is accepted and ignored: accounts carry no authorship flag.
	// Record authorship lives in checkpoints/transactions ("user" | "banksync")
	// plus account_links, mirroring the retired whole-model PUT contract.
	Source *string `json:"source,omitempty"`
}

func (b accountBody) toAccount(id string) types.Account {
	// A sent value sets the day; an explicit null clears it to unknown; an
	// omitted field carries no day here (update keeps the stored value).
	var closingDay *int
	if b.StatementClosingDay.sent && !b.StatementClosingDay.cleared {
		day := b.StatementClosingDay.day
		closingDay = &day
	}
	out := types.Account{
		Name: b.Name, Kind: b.Kind,
		MinBalance: b.MinBalance, MaxBalance: b.MaxBalance,
		Color: b.Color, Enabled: b.Enabled,
		DisplayBasis:        b.DisplayBasis,
		StatementClosingDay: closingDay,
	}
	if b.ID != nil {
		out.ID = *b.ID
	}
	if id != "" {
		out.ID = id
	}
	return out
}

// closingDayUpdate is the tri-state wire shape for statementClosingDay on
// account writes. sent is false when the field is omitted (update keeps the
// stored day); sent with cleared is explicit JSON null (clear back to
// unknown); sent with a number sets a day 1..31.
type closingDayUpdate struct {
	sent    bool
	cleared bool
	day     int
}

// UnmarshalJSON records presence. A key that is present calls this method;
// absent keys leave the zero value untouched.
func (c *closingDayUpdate) UnmarshalJSON(data []byte) error {
	c.sent = true
	if string(data) == "null" {
		c.cleared = true
		return nil
	}
	var day int
	if err := json.Unmarshal(data, &day); err != nil {
		return err
	}
	if day < 1 || day > 31 {
		return fmt.Errorf("statementClosingDay must be between 1 and 31")
	}
	c.day = day
	return nil
}

// Schema exposes a nullable integer 1..31; omission stays optional.
func (closingDayUpdate) Schema(_ huma.Registry) *huma.Schema {
	one := 1.0
	thirtyOne := 31.0
	return &huma.Schema{Type: huma.TypeInteger, Nullable: true, Minimum: &one, Maximum: &thirtyOne}
}

type accountInput struct {
	Body accountBody `json:"body"`
}

type accountOutput struct {
	Body writeResult[types.Account] `json:"body"`
}

func accountID(account types.Account) string { return account.ID }

// resolveClosingDay applies update semantics for statementClosingDay. An
// omitted field keeps the stored day for a credit card; an explicit clear
// (JSON null) resets to unknown; a sent number sets it. Changing a card to
// another kind clears its day; an account becoming a card starts unknown
// unless the same write sets a day. A number sent for a non-card kind is
// left in place so validation rejects it; every non-card otherwise stores
// NULL.
func resolveClosingDay(update closingDayUpdate, kind types.AccountKind, stored *types.Account) *int {
	if kind != types.AccountKindCreditCard {
		// A number sent for a non-card kind is left in place so validation
		// rejects it; changing a card to another kind clears its day.
		if update.sent && !update.cleared {
			day := update.day
			return &day
		}
		return nil
	}
	if update.sent {
		if update.cleared {
			return nil
		}
		day := update.day
		return &day
	}
	if stored != nil && stored.Kind == types.AccountKindCreditCard {
		return stored.StatementClosingDay
	}
	return nil
}

// resolveClosingDaySource applies provenance for an account write. An owner
// write that sets or clears the day is owner provenance. Changing a card to
// another kind clears provenance with the day. Any other write keeps the
// stored provenance, including an explicit owner clear that blocks later
// auto-fill. Kind confirmation never sets provenance here; it fills through
// maybeFillClosingDay below.
func resolveClosingDaySource(update closingDayUpdate, kind types.AccountKind, stored *types.Account) *string {
	if kind != types.AccountKindCreditCard {
		return nil
	}
	if update.sent {
		source := types.ClosingDaySourceOwner
		return &source
	}
	if stored != nil && stored.Kind == types.AccountKindCreditCard {
		return stored.StatementClosingDaySource
	}
	return nil
}

// resolveKindSource applies kind provenance for an owner account write. A
// write that changes the kind to a different value is owner provenance; a
// write resubmitting the stored kind preserves the stored provenance, so
// editing a name or closing day never flips a system classification. The
// account body carries no kind-source field, so clients cannot forge it;
// the store enforces the same rule for non-API writers.
func resolveKindSource(kind types.AccountKind, stored *types.Account) *string {
	if stored != nil && kind == stored.Kind {
		return stored.KindSource
	}
	source := types.KindSourceOwner
	return &source
}

// maybeFillClosingDay fills an unknown card day from the current active,
// non-dismissed, strong closing-day finding when the owner never touched the
// day: the account is a credit card with no day and no provenance, and this
// write sets no day itself. An explicit owner clear (source owner with no
// day) blocks the fill. It runs before validation so the filled day passes
// through the ordinary finance write contract.
func maybeFillClosingDay(st interface {
	ClosingDaySuggestion(accountID string) (int, bool, error)
}, account *types.Account, update closingDayUpdate) error {
	if account.Kind != types.AccountKindCreditCard || account.StatementClosingDay != nil || account.StatementClosingDaySource != nil || update.sent {
		return nil
	}
	day, ok, err := st.ClosingDaySuggestion(account.ID)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	account.StatementClosingDay = &day
	source := types.ClosingDaySourceDetected
	account.StatementClosingDaySource = &source
	return nil
}

// findModelAccount returns the stored account with id, or nil when absent.
func findModelAccount(model *types.FinancialModel, id string) *types.Account {
	if model == nil {
		return nil
	}
	for i := range model.Accounts {
		if model.Accounts[i].ID == id {
			return &model.Accounts[i]
		}
	}
	return nil
}

func accountObservation(body accountBody) (*float64, int64, error) {
	if body.Balance == nil && body.ObservedAt == nil {
		return nil, 0, nil
	}
	if body.Balance == nil || body.ObservedAt == nil || *body.ObservedAt <= 0 {
		return nil, 0, huma.Error422UnprocessableEntity("balance and observedAt must be sent together; observedAt must carry the exact observation time as Unix seconds")
	}
	return body.Balance, *body.ObservedAt, nil
}

func (s *handler) createAccount(ctx context.Context, input *accountInput) (*accountOutput, error) {
	if input.Body.Kind == types.AccountKindDebt {
		return nil, huma.Error422UnprocessableEntity("Create debt through the debt form backed by POST /v1/loans so principal, interest, and rules stay consistent.")
	}
	account := input.Body.toAccount("")
	if account.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		account.ID = id.String()
	}
	// A created account without a basis shows available. Default empty
	// only; unknown values stay raw so validation rejects them like PATCH.
	if account.DisplayBasis == "" {
		account.DisplayBasis = types.DisplayBasisAvailable
	}
	if account.DisplayBasis != "" && !account.DisplayBasis.Valid() {
		return nil, huma.Error422UnprocessableEntity("displayBasis must be available or posted")
	}
	account.StatementClosingDaySource = resolveClosingDaySource(input.Body.StatementClosingDay, account.Kind, nil)
	ownerKind := types.KindSourceOwner
	account.KindSource = &ownerKind
	if err := maybeFillClosingDay(s.store, &account, input.Body.StatementClosingDay); err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	balance, observedAt, err := accountObservation(input.Body)
	if err != nil {
		return nil, err
	}
	account.Display = types.PassthroughDisplay(account.ID, account.Name)
	row, issues, saved, revision, err := runFinanceRowWrite(ctx, s, func(model *types.FinancialModel) {
		model.Accounts = replaceByID(model.Accounts, account.ID, accountID, account)
		if balance != nil {
			pending := types.Checkpoint{AccountID: account.ID, Balance: *balance, Source: store.SourceUser, ObservedAt: observedAt}
			model.Checkpoints = replaceByID(model.Checkpoints, checkpointKey(pending), checkpointKey, pending)
		}
	}, func() (types.Account, error) {
		return s.store.CreateAccountWithBalance(account, balance, observedAt)
	})
	if err != nil {
		return nil, err
	}
	return &accountOutput{Body: writeResult[types.Account]{Result: row, Issues: issues, Saved: saved, Revision: revision}}, nil
}

func (s *handler) updateAccount(ctx context.Context, input *struct {
	ID   string      `path:"id"`
	Body accountBody `json:"body"`
}) (*accountOutput, error) {
	account := input.Body.toAccount(input.ID)
	balance, observedAt, err := accountObservation(input.Body)
	if err != nil {
		return nil, err
	}
	guard := func(model *types.FinancialModel) error {
		if existing := findModelAccount(model, input.ID); existing != nil &&
			existing.Kind == types.AccountKindCreditCard && account.Kind != types.AccountKindCreditCard {
			live, err := s.cardHasLiveAllocations(input.ID)
			if err != nil {
				return apierror.Internal(ctx, err)
			}
			if live {
				return huma.Error409Conflict("This card still has confirmed statement allocations. Dismiss them before changing its account kind.")
			}
		}
		if requireOrdinaryAccount(model, input.ID) == nil {
			if account.Kind != types.AccountKindDebt {
				return nil
			}
			for _, existing := range model.Accounts {
				if existing.ID != input.ID {
					continue
				}
				if existing.Kind == types.AccountKindDebt {
					return nil
				}
				return huma.Error422UnprocessableEntity("Convert an existing account to debt through PUT /v1/loans/{id} so principal, interest, and rules stay consistent.")
			}
			return nil
		}
		// A grouped visible account accepts display-basis-only updates:
		// the visible row owns the choice, and nothing else on a loan
		// may change outside its loan form.
		existing := findModelAccount(model, input.ID)
		if existing == nil || existing.Display == nil || types.IsPassthroughDisplay(existing.Display, existing.ID) {
			return requireOrdinaryAccount(model, input.ID)
		}
		basis := input.Body.DisplayBasis
		body := input.Body
		nameOK := body.Name == existing.Name ||
			(existing.Display != nil && body.Name == existing.Display.Name)
		closingChanged := body.StatementClosingDay.sent
		if body.Balance != nil || body.MinBalance != nil || body.MaxBalance != nil || body.Color != nil ||
			!nameOK || body.Kind != existing.Kind || body.Enabled != existing.Enabled || closingChanged {
			return huma.Error409Conflict("Edit this account through its loan form so principal, interest, and rules stay consistent.")
		}
		if basis == "" || !basis.Valid() {
			return huma.Error422UnprocessableEntity("displayBasis must be available or posted")
		}
		return nil
	}
	var fillErr error
	row, issues, saved, revision, err := runFinanceRowWriteGuarded(ctx, s, guard, func(model *types.FinancialModel) {
		if existing := findModelAccount(model, input.ID); existing != nil && existing.Display != nil && !types.IsPassthroughDisplay(existing.Display, existing.ID) {
			// Basis-only: persist stored scalars and the grouped display
			// verbatim so the loan linkage survives. The persist closure
			// below writes this same account.
			account = *existing
			account.DisplayBasis = input.Body.DisplayBasis
			model.Accounts = replaceByID(model.Accounts, account.ID, accountID, account)
		} else {
			account.Display = types.PassthroughDisplay(account.ID, account.Name)
			stored := findModelAccount(model, account.ID)
			if stored != nil {
				if account.DisplayBasis == "" {
					account.DisplayBasis = stored.DisplayBasis
				}
			} else if account.DisplayBasis == "" {
				account.DisplayBasis = types.DisplayBasisAvailable
			}
			account.StatementClosingDay = resolveClosingDay(input.Body.StatementClosingDay, account.Kind, stored)
			account.StatementClosingDaySource = resolveClosingDaySource(input.Body.StatementClosingDay, account.Kind, stored)
			account.KindSource = resolveKindSource(account.Kind, stored)
			if fillErr = maybeFillClosingDay(s.store, &account, input.Body.StatementClosingDay); fillErr != nil {
				return
			}
			model.Accounts = replaceByID(model.Accounts, account.ID, accountID, account)
		}
		if balance != nil {
			pending := types.Checkpoint{AccountID: account.ID, Balance: *balance, Source: store.SourceUser, ObservedAt: observedAt}
			model.Checkpoints = replaceByID(model.Checkpoints, checkpointKey(pending), checkpointKey, pending)
		}
	}, func() (types.Account, error) {
		return s.store.UpdateAccountWithBalance(account, balance, observedAt)
	})
	if fillErr != nil {
		return nil, apierror.Internal(ctx, fillErr)
	}
	if err != nil {
		return nil, err
	}
	return &accountOutput{Body: writeResult[types.Account]{Result: row, Issues: issues, Saved: saved, Revision: revision}}, nil
}

type accountDeleteBody struct {
	DeletedID string                       `json:"deletedId"`
	Issues    []types.ModelValidationIssue `json:"issues"`
	Saved     bool                         `json:"saved"`
	Revision  string                       `json:"revision"`
}

type accountDeleteOutput struct {
	Body accountDeleteBody `json:"body"`
}

// deleteAccount delegates the complete cascade to the store. Validation
// rejections use the ordinary 200 save envelope; synced refusal and missing
// accounts map to 409 and 404.
func (s *handler) deleteAccount(ctx context.Context, input *struct {
	ID string `path:"id"`
}) (*accountDeleteOutput, error) {
	err := s.store.DeleteAccount(input.ID)
	if err != nil {
		var rejected store.AccountDeletionRejected
		if errors.As(err, &rejected) {
			revision, revisionErr := modelstate.CurrentRevision(s.store)
			if revisionErr != nil {
				return nil, apierror.Internal(ctx, revisionErr)
			}
			issues := rejected.Issues
			if issues == nil {
				issues = []types.ModelValidationIssue{}
			}
			return &accountDeleteOutput{Body: accountDeleteBody{DeletedID: input.ID, Issues: issues, Saved: false, Revision: revision}}, nil
		}
		switch {
		case errors.Is(err, store.ErrAccountSynced):
			return nil, huma.Error409Conflict(store.ErrAccountSynced.Error())
		case store.IsNotFound(err):
			return nil, huma.Error404NotFound("account not found")
		default:
			return nil, modelstate.WriteError(ctx, err)
		}
	}
	revision, err := modelstate.CurrentRevision(s.store)
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	return &accountDeleteOutput{Body: accountDeleteBody{DeletedID: input.ID, Issues: []types.ModelValidationIssue{}, Saved: true, Revision: revision}}, nil
}
