// Package sharing serves cross-user transaction authorization over HTTP
// (FND-02). Grants name one owner-scoped transaction and one audience and are
// issued only by the source owner for their own transactions: the owner is
// always the authenticated caller, so a group administrator cannot grant
// for another member. Reads re-evaluate current membership, exclusion,
// and revocation state in the store on every call.
//
// Status contract mirrors groups: unknown transactions, owners, or memberships
// report 404 (store.ErrNotFound), including reads by unauthorized callers
// so shared data is not enumerable. Denied member actions report 403
// (store.ErrGroupForbidden). Rejected input reports 400
// (store.ErrGroupInvalid, message safe to show), and anything else reports
// 503 without leaking internals.
//
// Reads return the existing transaction shape only. There is no
// cross-user account, balance, model, secret, or receipt path here, and
// no delegated write path for another member's original: writes to a
// source original stay deferred, so non-GET methods on the read path
// report 405.
//
// Recipient-owned copies (SOC-02) expose their FND-04 link provenance at
// /v1/shared/copies/{copyId}/link (a read of the recipient's own memory,
// allowed in read-only mode) and a refresh at
// /v1/shared/copies/{copyId}/refresh that re-checks live authorization
// and source state. Refresh records its outcome on the link row and never
// rewrites the copy, so source changes surface only while authorized and
// the copy survives revocation.
//
// Every mutating social request carries a client-generated UUID request
// ID (`requestId` in the JSON body): retries return the recorded outcome
// byte-for-byte, key reuse across actions fails with 409, and failed
// attempts never consume the key. The refresh route accepts an optional
// `requestId` body and mints a server key when none travels. Committed
// mutations append one identity-only audit row each; there is no read route.
//
// Handlers register on the plan API's Huma router through Register (the
// composition root supplies Handler values over the application database)
// and enforce the read-only kill switch themselves so the established
// problem details below reach the client unchanged. Routes builds a
// standalone Huma router for embedders and tests.
package sharing

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/spending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Config carries transport policy shared with the plan API. Sharing obeys
// the global read-only kill switch: no exemption.
type Config struct {
	AllowedOrigins []string
	ReadOnly       bool
}

type database interface {
	EnsureGroupUser(issuer, subject string) (string, error)
	EnsureFinancialUser(userID, issuer, subject string) error
	User(userID string) (store.Store, error)
	CreateCardTotalShare(ownerID, groupID, accountID string) (store.CardTotalShare, error)
	RevokeCardTotalShare(ownerID, groupID, shareID string) (store.CardTotalShare, error)
	ListCardTotalShares(ownerID, groupID string) ([]store.CardTotalShare, error)
	ListSharedCardTotalAccess(requesterID string) ([]store.SharedCardTotalAccess, error)
	ListSharingGrants(ownerID string) ([]store.SharingGrant, error)
	GrantSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) (store.SharingGrant, error)
	RevokeSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) error
	ExcludeSharedTransaction(ownerID, transactionID, audienceType, audienceID, requestID string) (store.SharingGrant, error)
	RemoveSharedExclusion(ownerID, transactionID, audienceType, audienceID, requestID string) error
	ListSharedTransactions(requesterID string) ([]store.SharedTransactionRef, error)
	ReadSharedTransaction(ownerID, transactionID, requesterID string) (types.Transaction, error)
	PreviewSharingPolicyDraft(ownerID, groupID string, input store.SharingPolicyInput) (store.SharingPolicyPreview, error)
	GetSharingPolicy(ownerID, groupID string) (store.SharingPolicy, error)
	SetSharingPolicy(ownerID, groupID string, input store.SharingPolicyInput) (store.SharingPolicy, error)
	CopySharedTransaction(ownerID, transactionID, requesterID, requestID string) (types.Transaction, error)
	ListGroupSharedFeed(requesterID, groupID string) ([]store.GroupFeedItem, error)
}

// Handler routes sharing requests. The identity middleware supplies Principal.
type Handler struct {
	db       database
	issuer   string
	readOnly bool
	origins  []string
}

func New(db database, issuer string, config Config) *Handler {
	return &Handler{db: db, issuer: issuer, readOnly: config.ReadOnly, origins: config.AllowedOrigins}
}

// Routes builds a standalone router serving the sharing operations with
// the shared CORS enforcement and panic recovery. Production mounts
// Register on the plan API router instead, which owns CORS and the
// OpenAPI spec.
func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Use(middleware.Recoverer)
	config := huma.DefaultConfig("Net Worth Estimator API", "1.0.0")
	humaAPI := humachi.New(router, config)
	h.Register(humaAPI)
	return api.CORSMiddleware(h.origins)(router)
}

// Register adds every sharing operation to the given Huma API. Request
// fields stay optional at the transport layer so domain validation in the
// store keeps its established 400 contract. The shared-read path splits
// the users/<hash> owner resource across two path segments; the handler
// rejoins them through resourceOwner.
func (h *Handler) Register(humaAPI huma.API) {
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, DefaultStatus: status,
			Metadata: map[string]any{api.OperationReadOnlyHandlerKey: true},
		}
	}
	huma.Register(humaAPI, op("list-sharing-grants", "GET", "/v1/shared/grants", "List the caller's sharing grants and exclusions", http.StatusOK), h.listGrants)
	huma.Register(humaAPI, op("grant-shared-transaction", "POST", "/v1/shared/grants", "Grant one transaction to an audience", http.StatusCreated), h.grantTransaction)
	huma.Register(humaAPI, op("revoke-shared-transaction", "DELETE", "/v1/shared/grants", "Revoke a transaction grant", http.StatusOK), h.revokeTransaction)
	huma.Register(humaAPI, op("exclude-shared-transaction", "POST", "/v1/shared/exclusions", "Exclude one audience from a transaction", http.StatusCreated), h.excludeTransaction)
	huma.Register(humaAPI, op("remove-shared-exclusion", "DELETE", "/v1/shared/exclusions", "Remove a transaction exclusion", http.StatusOK), h.removeExclusion)
	huma.Register(humaAPI, op("list-shared-transactions", "GET", "/v1/shared/transactions", "List transactions shared with the caller", http.StatusOK), h.listShared)
	huma.Register(humaAPI, op("get-shared-transaction", "GET", "/v1/shared/transactions/{ownerKind}/{ownerHash}/{transactionId}", "Read one authorized shared transaction", http.StatusOK), h.readShared)
	huma.Register(humaAPI, op("get-sharing-policy", "GET", "/v1/shared/policies/{groupId}", "Read the caller's automatic-sharing preference for a group", http.StatusOK), h.getPolicy)
	huma.Register(humaAPI, op("set-sharing-policy", "PUT", "/v1/shared/policies/{groupId}", "Set the caller's automatic-sharing preference for a group", http.StatusOK), h.setPolicy)
	huma.Register(humaAPI, op("preview-sharing-policy", "POST", "/v1/shared/policies/{groupId}/preview", "Preview exposure under a sharing preference draft", http.StatusOK), h.previewPolicy)
	huma.Register(humaAPI, op("copy-shared-transaction", "POST", "/v1/shared/copies", "Copy an authorized shared transaction", http.StatusCreated), h.copyTransaction)
	huma.Register(humaAPI, op("get-group-feed", "GET", "/v1/shared/groups/{groupId}/feed", "Read one group's authorized shared feed", http.StatusOK), h.groupFeed)
	huma.Register(humaAPI, op("create-card-total-share", "POST", "/v1/groups/{groupId}/card-total-shares", "Share one credit card's total spent with a group", http.StatusCreated), h.createCardTotalShare)
	huma.Register(humaAPI, op("list-card-total-shares", "GET", "/v1/groups/{groupId}/card-total-shares", "List the caller's card-total shares for a group", http.StatusOK), h.listCardTotalShares)
	huma.Register(humaAPI, op("revoke-card-total-share", "DELETE", "/v1/groups/{groupId}/card-total-shares/{shareId}", "Revoke one card-total share", http.StatusOK), h.revokeCardTotalShare)
	huma.Register(humaAPI, op("list-shared-card-totals", "GET", "/v1/shared/card-totals", "List card totals shared with the caller", http.StatusOK), h.listSharedCardTotals)
}

// storeError maps store results to the status contract. Validation
// messages are safe to show; conflicts carry no identities and are safe
// to show; anything else becomes a generic 503 without internals. Denied
// and missing reads both map to 404 upstream: the store reports ErrNotFound
// for either so existence is not enumerable. Conflict (409) carries no
// problem code, so unlike RESOURCE_CHANGED it never triggers session
// discovery.
func storeError(err error, notFound string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrGroupForbidden):
		return api.SocialProblem(http.StatusForbidden, "This action is not permitted for shared transactions.")
	case errors.Is(err, store.ErrSharingConflict):
		return api.SocialProblem(http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound), store.IsNotFound(err):
		return api.SocialProblem(http.StatusNotFound, notFound)
	case errors.Is(err, store.ErrGroupInvalid):
		return api.SocialProblem(http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid group request: "))
	default:
		return api.SocialProblem(http.StatusServiceUnavailable, "Shared transaction storage is temporarily unavailable.")
	}
}

// caller resolves the authenticated subject to its stable user ID. It is
// always the source owner for grant paths: there is no owner field to
// forge because the owner is never read from the request.
func (h *Handler) caller(ctx context.Context) (string, string, bool) {
	subject := identity.Subject(ctx)
	if subject == "" {
		return "", "", false
	}
	user, err := h.db.EnsureGroupUser(h.issuer, subject)
	if err != nil {
		return "", "", false
	}
	return user, subject, true
}

// locked rejects state-changing requests while the server is read-only,
// mirroring the plan API kill switch.
func (h *Handler) locked() error {
	if h.readOnly {
		return api.SocialProblem(http.StatusForbidden, "The server is read-only. Sharing cannot be changed right now.")
	}
	return nil
}

type grantInput struct {
	TransactionID string `json:"transactionId,omitempty"`
	AudienceType  string `json:"audienceType,omitempty"`
	AudienceID    string `json:"audienceId,omitempty"`
	RequestID     string `json:"requestId,omitempty"`
}

func trimGrantInput(input grantInput) grantInput {
	input.TransactionID = strings.TrimSpace(input.TransactionID)
	input.AudienceType = strings.TrimSpace(input.AudienceType)
	input.AudienceID = strings.TrimSpace(input.AudienceID)
	input.RequestID = strings.TrimSpace(input.RequestID)
	return input
}

type grantRequestInput struct {
	Body grantInput
}

type grantListOutput struct {
	Body struct {
		Grants []store.SharingGrant `json:"grants"`
	}
}

type grantOutput struct {
	Body struct {
		Grant store.SharingGrant `json:"grant"`
	}
}

type revokedGrantOutput struct {
	Body struct {
		Revoked string `json:"revoked"`
	}
}

type exclusionOutput struct {
	Body struct {
		Exclusion store.SharingGrant `json:"exclusion"`
	}
}

type removedExclusionOutput struct {
	Body struct {
		Removed string `json:"removed"`
	}
}

func (h *Handler) listGrants(ctx context.Context, _ *struct{}) (*grantListOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	grants, err := h.db.ListSharingGrants(owner)
	if err != nil {
		return nil, storeError(err, "Shared transactions not found.")
	}
	output := &grantListOutput{}
	output.Body.Grants = grants
	return output, nil
}

func (h *Handler) grantTransaction(ctx context.Context, input *grantRequestInput) (*grantOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	body := trimGrantInput(input.Body)
	grant, err := h.db.GrantSharedTransaction(owner, body.TransactionID, body.AudienceType, body.AudienceID, body.RequestID)
	if err != nil {
		return nil, storeError(err, "Transaction not found.")
	}
	output := &grantOutput{}
	output.Body.Grant = grant
	return output, nil
}

func (h *Handler) revokeTransaction(ctx context.Context, input *grantRequestInput) (*revokedGrantOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	body := trimGrantInput(input.Body)
	if err := h.db.RevokeSharedTransaction(owner, body.TransactionID, body.AudienceType, body.AudienceID, body.RequestID); err != nil {
		return nil, storeError(err, "Grant not found.")
	}
	output := &revokedGrantOutput{}
	output.Body.Revoked = body.TransactionID
	return output, nil
}

func (h *Handler) excludeTransaction(ctx context.Context, input *grantRequestInput) (*exclusionOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	body := trimGrantInput(input.Body)
	exclusion, err := h.db.ExcludeSharedTransaction(owner, body.TransactionID, body.AudienceType, body.AudienceID, body.RequestID)
	if err != nil {
		return nil, storeError(err, "Transaction not found.")
	}
	output := &exclusionOutput{}
	output.Body.Exclusion = exclusion
	return output, nil
}

func (h *Handler) removeExclusion(ctx context.Context, input *grantRequestInput) (*removedExclusionOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	body := trimGrantInput(input.Body)
	if err := h.db.RemoveSharedExclusion(owner, body.TransactionID, body.AudienceType, body.AudienceID, body.RequestID); err != nil {
		return nil, storeError(err, "Exclusion not found.")
	}
	output := &removedExclusionOutput{}
	output.Body.Removed = body.TransactionID
	return output, nil
}

type sharedListOutput struct {
	Body struct {
		Shared []store.SharedTransactionRef `json:"shared"`
	}
}

func (h *Handler) listShared(ctx context.Context, _ *struct{}) (*sharedListOutput, error) {
	requester, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to view shared transactions.")
	}
	refs, err := h.db.ListSharedTransactions(requester)
	if err != nil {
		return nil, storeError(err, "Shared transactions not found.")
	}
	output := &sharedListOutput{}
	output.Body.Shared = refs
	return output, nil
}

type sharedReadInput struct {
	OwnerKind     string `path:"ownerKind"`
	OwnerHash     string `path:"ownerHash"`
	TransactionID string `path:"transactionId"`
}

type sharedReadOutput struct {
	Body struct {
		OwnerUserID string            `json:"ownerUserId"`
		Transaction types.Transaction `json:"transaction"`
	}
}

// readShared returns one authorized transaction in the existing
// transaction shape. The owner segment uses the user-resource form
// (users/<64hex>) matching Waypoint-Resource values; anything else,
// including forged owner IDs, reports 404.
func (h *Handler) readShared(ctx context.Context, input *sharedReadInput) (*sharedReadOutput, error) {
	requester, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to view shared transactions.")
	}
	owner, err := resourceOwner(input.OwnerKind + "/" + input.OwnerHash)
	if err != nil {
		return nil, api.SocialProblem(http.StatusNotFound, "Shared transaction not found.")
	}
	transaction, err := h.db.ReadSharedTransaction(owner, input.TransactionID, requester)
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &sharedReadOutput{}
	output.Body.OwnerUserID = owner
	output.Body.Transaction = transaction
	return output, nil
}

type policyInput struct {
	Enabled    bool     `json:"enabled,omitempty"`
	AccountIDs []string `json:"accountIds,omitempty"`
	StartDate  string   `json:"startDate,omitempty"`
	EndDate    string   `json:"endDate,omitempty"`
}

func (input policyInput) storeInput() store.SharingPolicyInput {
	return store.SharingPolicyInput{
		Enabled:    input.Enabled,
		AccountIDs: input.AccountIDs,
		StartDate:  strings.TrimSpace(input.StartDate),
		EndDate:    strings.TrimSpace(input.EndDate),
	}
}

type policyPathInput struct {
	GroupID string `path:"groupId"`
}

type policyBodyInput struct {
	GroupID string `path:"groupId"`
	Body    policyInput
}

type policyOutput struct {
	Body struct {
		Policy store.SharingPolicy `json:"policy"`
	}
}

type previewOutput struct {
	Body struct {
		Preview store.SharingPolicyPreview `json:"preview"`
	}
}

// servePolicies semantics: the owner is always the authenticated caller:
// there is no owner field to forge, so a group administrator cannot read
// or force another member's consent. An absent preference reports 404,
// which means automatic sharing is off.
func (h *Handler) getPolicy(ctx context.Context, input *policyPathInput) (*policyOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	policy, err := h.db.GetSharingPolicy(owner, input.GroupID)
	if err != nil {
		return nil, storeError(err, "Sharing preference not found.")
	}
	output := &policyOutput{}
	output.Body.Policy = policy
	return output, nil
}

func (h *Handler) setPolicy(ctx context.Context, input *policyBodyInput) (*policyOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	policy, err := h.db.SetSharingPolicy(owner, input.GroupID, input.Body.storeInput())
	if err != nil {
		return nil, storeError(err, "Sharing preference not found.")
	}
	output := &policyOutput{}
	output.Body.Policy = policy
	return output, nil
}

func (h *Handler) previewPolicy(ctx context.Context, input *policyBodyInput) (*previewOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share transactions.")
	}
	// Preview persists nothing, so the read-only guard does not apply:
	// the consent screen can count exposure while writes are locked.
	preview, err := h.db.PreviewSharingPolicyDraft(owner, input.GroupID, input.Body.storeInput())
	if err != nil {
		return nil, storeError(err, "Sharing preference not found.")
	}
	output := &previewOutput{}
	output.Body.Preview = preview
	return output, nil
}

// Card-total-only sharing. A grant names one owner's enabled credit card
// and one group audience; it never authorizes transaction rows. Writes
// follow the sharing-policy rule (the caller is always the consenting
// owner and must currently belong to the group). The recipient read
// returns aggregates only, computed server-side from the owner's Safe
// Spending per-card window, so no transaction row, merchant, or
// per-transaction amount or date can reach the response by construction.

type cardTotalShareCreateInput struct {
	GroupID string `path:"groupId"`
	Body    struct {
		AccountID string `json:"accountId,omitempty"`
	}
}

type cardTotalSharePathInput struct {
	GroupID string `path:"groupId"`
	ShareID string `path:"shareId"`
}

type cardTotalShareOutput struct {
	Body struct {
		Share store.CardTotalShare `json:"share"`
	}
}

type cardTotalShareListOutput struct {
	Body struct {
		Shares []store.CardTotalShare `json:"shares"`
	}
}

type revokedCardTotalShareOutput struct {
	Body struct {
		Revoked string `json:"revoked"`
	}
}

type sharedCardTotalsOutput struct {
	Body struct {
		Totals []store.SharedCardTotal `json:"totals"`
	}
}

func (h *Handler) createCardTotalShare(ctx context.Context, input *cardTotalShareCreateInput) (*cardTotalShareOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share card totals.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	share, err := h.db.CreateCardTotalShare(owner, input.GroupID, strings.TrimSpace(input.Body.AccountID))
	if err != nil {
		return nil, storeError(err, "Sharing preference not found.")
	}
	output := &cardTotalShareOutput{}
	output.Body.Share = share
	return output, nil
}

func (h *Handler) listCardTotalShares(ctx context.Context, input *policyPathInput) (*cardTotalShareListOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share card totals.")
	}
	shares, err := h.db.ListCardTotalShares(owner, input.GroupID)
	if err != nil {
		return nil, storeError(err, "Sharing preference not found.")
	}
	output := &cardTotalShareListOutput{}
	output.Body.Shares = shares
	return output, nil
}

func (h *Handler) revokeCardTotalShare(ctx context.Context, input *cardTotalSharePathInput) (*revokedCardTotalShareOutput, error) {
	owner, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to share card totals.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	share, err := h.db.RevokeCardTotalShare(owner, input.GroupID, input.ShareID)
	if err != nil {
		return nil, storeError(err, "Card-total share not found.")
	}
	output := &revokedCardTotalShareOutput{}
	output.Body.Revoked = share.ID
	return output, nil
}

// listSharedCardTotals serves the recipient read: every active grant
// where the caller and the owner both currently belong to the grant's
// group (live membership, re-checked in the store query), the account
// still exists in the owner's workspace as an enabled credit card, and
// the total computes from the owner's current rows. Grants failing any
// condition are omitted, never errored. Each owner's model loads once;
// the response carries aggregates only.
func (h *Handler) listSharedCardTotals(ctx context.Context, _ *struct{}) (*sharedCardTotalsOutput, error) {
	requester, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to view shared card totals.")
	}
	access, err := h.db.ListSharedCardTotalAccess(requester)
	if err != nil {
		return nil, storeError(err, "Shared card totals not found.")
	}
	totals := []store.SharedCardTotal{}
	cut := time.Now().Unix()
	type ownerData struct {
		input    spending.Input
		accounts map[string]types.Account
	}
	owners := map[string]*ownerData{}
	omit := map[string]bool{}
	for _, item := range access {
		share := item.Share
		data, loaded := owners[share.OwnerUserID]
		if !loaded {
			if omit[share.OwnerUserID] {
				continue
			}
			ownerStore, err := h.db.User(share.OwnerUserID)
			if err != nil {
				if store.IsNotFound(err) {
					omit[share.OwnerUserID] = true
					continue
				}
				return nil, storeError(err, "Shared card totals not found.")
			}
			model, _, err := ownerStore.LoadModelWithRevision()
			if err != nil {
				return nil, storeError(err, "Shared card totals not found.")
			}
			settings, err := ownerStore.GetSafeSpendingSettings()
			if err != nil {
				return nil, storeError(err, "Shared card totals not found.")
			}
			profile, err := ownerStore.GetFinancialProfile()
			if err != nil {
				return nil, storeError(err, "Shared card totals not found.")
			}
			summary, recordedAmounts := safespending.BuildWithRecordedAmounts(model, settings, profile, cut)
			var categories map[string]types.TransactionCategory
			var accounts []types.Account
			var schedules []types.Schedule
			var rows []spending.Row
			if model != nil {
				accounts = model.Accounts
				schedules = model.Schedules
				ids := make([]string, 0, len(model.Transactions))
				for _, tx := range model.Transactions {
					ids = append(ids, tx.ID)
				}
				categories, err = ownerStore.LoadTransactionCategories(ids)
				if err != nil {
					return nil, storeError(err, "Shared card totals not found.")
				}
				rows = spending.RecordedRows(model, recordedAmounts, categories)
			}
			links, err := ownerStore.ListTransferLinks()
			if err != nil {
				return nil, storeError(err, "Shared card totals not found.")
			}
			byID := map[string]types.Account{}
			for _, account := range accounts {
				byID[account.ID] = account
			}
			data = &ownerData{
				input: spending.Input{
					Rows:          rows,
					Accounts:      accounts,
					Schedules:     schedules,
					Summary:       summary,
					TransferLinks: links,
				},
				accounts: byID,
			}
			owners[share.OwnerUserID] = data
		}
		account, found := data.accounts[share.AccountID]
		if !found || !account.Enabled || account.Kind != types.AccountKindCreditCard {
			continue
		}
		total := spending.CardTotalForAccount(data.input, share.AccountID)
		totals = append(totals, store.SharedCardTotal{
			OwnerUserID:       share.OwnerUserID,
			SourceDisplayName: item.SourceDisplayName,
			GroupID:           share.GroupID,
			AccountID:         share.AccountID,
			AccountName:       account.Name,
			Total:             total.Amount,
			Unavailable:       total.Unavailable,
			PeriodStart:       total.PeriodStart,
			Through:           total.Through,
		})
	}
	output := &sharedCardTotalsOutput{}
	output.Body.Totals = totals
	return output, nil
}

type copyInput struct {
	Body struct {
		Owner         string `json:"owner,omitempty"`
		TransactionID string `json:"transactionId,omitempty"`
		RequestID     string `json:"requestId,omitempty"`
	}
}

type copyOutput struct {
	Body struct {
		Transaction types.Transaction `json:"transaction"`
	}
}

func (h *Handler) copyTransaction(ctx context.Context, input *copyInput) (*copyOutput, error) {
	requester, subject, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to accept shared transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	owner, err := resourceOwner(strings.TrimSpace(input.Body.Owner))
	if err != nil || strings.TrimSpace(input.Body.TransactionID) == "" {
		return nil, api.SocialProblem(http.StatusBadRequest, "The sharing request is invalid.")
	}
	// Accepting seeds the recipient's private model when this is their
	// first financial access, mirroring first-authorized-access
	// provisioning. Copies are ordinary recipient rows afterwards.
	if err := h.db.EnsureFinancialUser(requester, h.issuer, subject); err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Shared transaction storage is temporarily unavailable.")
	}
	copied, err := h.db.CopySharedTransaction(owner, strings.TrimSpace(input.Body.TransactionID), requester, strings.TrimSpace(input.Body.RequestID))
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &copyOutput{}
	output.Body.Transaction = copied
	return output, nil
}

type groupFeedInput struct {
	GroupID   string   `path:"groupId"`
	StartDate string   `query:"startDate"`
	EndDate   string   `query:"endDate"`
	Member    []string `query:"member,explode"`
	Direction []string `query:"direction,explode"`
	Limit     string   `query:"limit"`
	Cursor    string   `query:"cursor"`
}

type feedPage struct {
	NextCursor string `json:"nextCursor"`
	HasMore    bool   `json:"hasMore"`
}

type groupFeedOutput struct {
	Body struct {
		GroupID string                `json:"groupId"`
		Items   []store.GroupFeedItem `json:"items"`
		Totals  store.GroupFeedTotals `json:"totals"`
		Page    feedPage              `json:"page"`
	}
}

// groupFeed serves one group's shared transaction feed (GRP-03): the
// requester's authorized transactions in that group, each listed once with its
// source member and audiences, plus viewer-specific totals over the
// filtered set. Date, member, and direction filters narrow the authorized
// set for navigation only and never widen eligibility. Pagination is a
// keyset over the owner-then-transaction order: cursor names the last item of
// the previous page. Filters, totals, and pages all derive from the same
// gated read, so counts and sums always describe exactly the listed set.
func (h *Handler) groupFeed(ctx context.Context, input *groupFeedInput) (*groupFeedOutput, error) {
	requester, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to view shared transactions.")
	}
	if _, err := uuid.Parse(input.GroupID); err != nil {
		return nil, api.SocialProblem(http.StatusNotFound, "Shared transactions not found.")
	}
	items, err := h.db.ListGroupSharedFeed(requester, input.GroupID)
	if err != nil {
		return nil, storeError(err, "Shared transactions not found.")
	}
	query := url.Values{}
	if input.StartDate != "" {
		query.Set("startDate", input.StartDate)
	}
	if input.EndDate != "" {
		query.Set("endDate", input.EndDate)
	}
	for _, member := range input.Member {
		query.Add("member", member)
	}
	for _, direction := range input.Direction {
		query.Add("direction", direction)
	}
	if input.Limit != "" {
		query.Set("limit", input.Limit)
	}
	if input.Cursor != "" {
		query.Set("cursor", input.Cursor)
	}
	filters, err := parseFeedFilters(query)
	if err != nil {
		return nil, api.SocialProblem(http.StatusBadRequest, err.Error())
	}
	filtered := applyFeedFilters(items, filters)
	totals := sumFeedTotals(filtered)
	page, next, hasMore := pageFeedItems(filtered, filters.cursor, filters.limit)
	output := &groupFeedOutput{}
	output.Body.GroupID = input.GroupID
	output.Body.Items = page
	output.Body.Totals = totals
	output.Body.Page = feedPage{NextCursor: next, HasMore: hasMore}
	return output, nil
}

// feedDirection classifies a transaction by money movement: external inflow,
// external outflow, or an account-to-account transfer. Rows with neither
// side classify nowhere and appear only when no direction filter applies.
func feedDirection(transaction types.Transaction) string {
	switch {
	case transaction.SourceAccountID == nil && len(transaction.Destinations) > 0:
		return "in"
	case transaction.SourceAccountID != nil && len(transaction.Destinations) == 0:
		return "out"
	case transaction.SourceAccountID != nil && len(transaction.Destinations) > 0:
		return "transfer"
	default:
		return ""
	}
}

type feedFilters struct {
	start     string
	end       string
	members   map[string]bool
	direction map[string]bool
	cursor    feedCursor
	limit     int
}

type feedCursor struct {
	set         bool
	owner       string
	transaction string
}

// parseFeedFilters reads the navigation filters. Every rejection is a 400
// with a plain-language reason: dates are YYYY-MM-DD days, members are
// user resources, directions are money in, money out, or transfer, and the
// page takes at most 100 items.
func parseFeedFilters(query url.Values) (feedFilters, error) {
	filters := feedFilters{
		start:     strings.TrimSpace(query.Get("startDate")),
		end:       strings.TrimSpace(query.Get("endDate")),
		members:   map[string]bool{},
		direction: map[string]bool{},
		limit:     20,
	}
	for _, day := range []string{filters.start, filters.end} {
		if day == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", day); err != nil {
			return feedFilters{}, errors.New("Filter dates use YYYY-MM-DD.")
		}
	}
	if filters.start != "" && filters.end != "" && filters.start > filters.end {
		return feedFilters{}, errors.New("The start date is after the end date.")
	}
	for _, member := range query["member"] {
		owner, err := resourceOwner(strings.TrimSpace(member))
		if err != nil {
			return feedFilters{}, errors.New("Member filters name a user.")
		}
		filters.members[owner] = true
	}
	for _, direction := range query["direction"] {
		switch strings.TrimSpace(direction) {
		case "in", "out", "transfer":
			filters.direction[strings.TrimSpace(direction)] = true
		default:
			return feedFilters{}, errors.New("Direction filters are money in, money out, or transfer.")
		}
	}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return feedFilters{}, errors.New("A page takes 1 to 100 transactions.")
		}
		filters.limit = limit
	}
	if raw := strings.TrimSpace(query.Get("cursor")); raw != "" {
		cursor, err := decodeFeedCursor(raw)
		if err != nil {
			return feedFilters{}, errors.New("The page cursor is invalid. Start from the first page.")
		}
		filters.cursor = cursor
	}
	return filters, nil
}

// applyFeedFilters narrows the gated feed for navigation. Items arrive
// authorized; filtering only hides, so eligibility never widens here.
func applyFeedFilters(items []store.GroupFeedItem, filters feedFilters) []store.GroupFeedItem {
	if filters.start == "" && filters.end == "" && len(filters.members) == 0 && len(filters.direction) == 0 {
		return items
	}
	filtered := []store.GroupFeedItem{}
	for _, item := range items {
		if len(filters.members) > 0 && !filters.members[item.OwnerUserID] {
			continue
		}
		if len(filters.direction) > 0 && !filters.direction[feedDirection(item.Transaction)] {
			continue
		}
		if filters.start != "" || filters.end != "" {
			day := time.Unix(item.Transaction.TransactionTime, 0).UTC().Format("2006-01-02")
			if filters.start != "" && day < filters.start {
				continue
			}
			if filters.end != "" && day > filters.end {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// sumFeedTotals computes viewer-specific totals over the filtered feed:
// one count per authorized transaction, the rounded sum of fixed amounts, and
// the pending and calculated-amount rows inside the count but outside the
// sum. Totals and pages derive from the same filtered set, so they always
// agree.
func sumFeedTotals(items []store.GroupFeedItem) store.GroupFeedTotals {
	totals := store.GroupFeedTotals{Count: len(items)}
	for _, item := range items {
		if item.Transaction.Pending {
			totals.PendingCount++
		}
		amount, fixed := store.FeedLiteralAmount(item.Transaction.Amount)
		if !fixed {
			totals.VaryingCount++
			continue
		}
		totals.TotalAmount += amount
	}
	totals.TotalAmount = money.Round(totals.TotalAmount)
	return totals
}

// pageFeedItems slices one keyset page over the owner-then-transaction order.
// The cursor names the last item of the previous page; items at or before
// it stay behind. The next cursor names the page's last item when more
// items remain.
func pageFeedItems(items []store.GroupFeedItem, cursor feedCursor, limit int) ([]store.GroupFeedItem, string, bool) {
	start := 0
	if cursor.set {
		for i, item := range items {
			if item.OwnerUserID == cursor.owner && item.Transaction.ID == cursor.transaction {
				start = i + 1
				break
			}
			if item.OwnerUserID > cursor.owner ||
				(item.OwnerUserID == cursor.owner && item.Transaction.ID > cursor.transaction) {
				start = i
				break
			}
			start = i + 1
		}
	}
	if start > len(items) {
		start = len(items)
	}
	end := start + limit
	hasMore := end < len(items)
	if end > len(items) {
		end = len(items)
	}
	page := items[start:end]
	if len(page) == 0 {
		return []store.GroupFeedItem{}, "", false
	}
	next := ""
	if hasMore {
		next = encodeFeedCursor(page[len(page)-1].OwnerUserID, page[len(page)-1].Transaction.ID)
	}
	return page, next, hasMore
}

func encodeFeedCursor(owner, transaction string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(owner + "\x00" + transaction))
}

func decodeFeedCursor(raw string) (feedCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return feedCursor{}, err
	}
	owner, transaction, found := strings.Cut(string(decoded), "\x00")
	if !found || owner == "" || transaction == "" {
		return feedCursor{}, errors.New("invalid feed cursor")
	}
	return feedCursor{set: true, owner: owner, transaction: transaction}, nil
}

// resourceOwner converts the user-resource form (users/<64hex>) used by
// Waypoint-Resource headers into the store user ID (user:<hex>). Browser
// fields never supply a store ID directly.
func resourceOwner(resource string) (string, error) {
	hash, ok := strings.CutPrefix(resource, "users/")
	if !ok || len(hash) != 64 {
		return "", errors.New("shared owner must be a user resource")
	}
	for _, c := range hash {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", errors.New("shared owner must be a user resource")
		}
	}
	return "user:" + hash, nil
}
