// Package inbox serves the received-share inbox over HTTP (FND-03): one
// place for transaction shares the caller received through FND-02 grants.
// Items derive from the ListSharedTransactions primitive; inbox rows only
// record the recipient's own decision, read, and dismissed state and
// never authorize. Previews appear only while the recipient is currently
// authorized; revoked shares surface as canceled without content.
//
// Status contract mirrors sharing: unknown or unauthorized shares report
// 404 (store.ErrNotFound) so shared data is not enumerable. Rejected
// input reports 400 (store.ErrGroupInvalid, message safe to show), and
// anything else reports 503 without leaking internals.
//
// Handlers register on the plan API's Huma router through Register (the
// composition root supplies Handler values over the application database)
// and enforce the read-only kill switch themselves so the established
// problem details below reach the client unchanged. Routes builds a
// standalone Huma router for embedders and tests.
package inbox

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// Config carries transport policy shared with the plan API. The inbox
// obeys the global read-only kill switch: no exemption.
type Config struct {
	AllowedOrigins []string
	ReadOnly       bool
}

type database interface {
	EnsureGroupUser(issuer, subject string) (string, error)
	EnsureFinancialUser(userID, issuer, subject string) error
	ListInboxItems(recipientID string) ([]store.InboxShareItem, error)
	AcceptInboxShare(recipientID, ownerID, transactionID string) (store.InboxShareItem, error)
	DeclineInboxShare(recipientID, ownerID, transactionID string) (store.InboxShareItem, error)
	SetInboxShareDismissed(recipientID, ownerID, transactionID string, dismissed bool) (store.InboxShareItem, error)
	SetInboxShareRead(recipientID, ownerID, transactionID string, read bool) (store.InboxShareItem, error)
}

// Handler routes inbox requests. The identity middleware supplies Principal.
type Handler struct {
	db       database
	issuer   string
	readOnly bool
	origins  []string
}

func New(db database, issuer string, config Config) *Handler {
	return &Handler{db: db, issuer: issuer, readOnly: config.ReadOnly, origins: config.AllowedOrigins}
}

// Routes builds a standalone router serving the inbox operations with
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

// Register adds every inbox operation to the given Huma API. Request
// fields stay optional at the transport layer so the handlers keep their
// established 400 contract for malformed share references.
func (h *Handler) Register(humaAPI huma.API) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, DefaultStatus: http.StatusOK,
			Metadata: map[string]any{api.OperationReadOnlyHandlerKey: true},
		}
	}
	huma.Register(humaAPI, op("list-inbox", "GET", "/v1/inbox", "List received shares"), h.listInbox)
	huma.Register(humaAPI, op("accept-inbox-share", "POST", "/v1/inbox/shares/accept", "Accept a received share"), h.acceptShare)
	huma.Register(humaAPI, op("decline-inbox-share", "POST", "/v1/inbox/shares/decline", "Decline a received share"), h.declineShare)
	huma.Register(humaAPI, op("dismiss-inbox-share", "POST", "/v1/inbox/shares/dismiss", "Dismiss or unhide a received share"), h.dismissShare)
	huma.Register(humaAPI, op("mark-inbox-share-read", "POST", "/v1/inbox/shares/read", "Mark a received share read or unread"), h.markShareRead)
}

// storeError maps store results to the status contract. Validation
// messages are safe to show; anything else becomes a generic 503 without
// internals. Missing and denied shares both map to 404 upstream: the
// store reports ErrNotFound for either so existence is not enumerable.
func storeError(err error, notFound string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrGroupForbidden):
		return api.SocialProblem(http.StatusForbidden, "This action is not permitted for shared transactions.")
	case errors.Is(err, store.ErrNotFound), store.IsNotFound(err):
		return api.SocialProblem(http.StatusNotFound, notFound)
	case errors.Is(err, store.ErrGroupInvalid):
		return api.SocialProblem(http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid group request: "))
	default:
		return api.SocialProblem(http.StatusServiceUnavailable, "Shared transaction storage is temporarily unavailable.")
	}
}

// caller resolves the authenticated subject to its stable user ID.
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
		return api.SocialProblem(http.StatusForbidden, "The server is read-only. The inbox cannot be changed right now.")
	}
	return nil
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

type shareInput struct {
	Owner         string `json:"owner,omitempty"`
	TransactionID string `json:"transactionId,omitempty"`
}

func decodeShareInput(input shareInput) (owner, transactionID string, ok bool) {
	owner, err := resourceOwner(strings.TrimSpace(input.Owner))
	if err != nil {
		return "", "", false
	}
	transactionID = strings.TrimSpace(input.TransactionID)
	if transactionID == "" {
		return "", "", false
	}
	return owner, transactionID, true
}

type listInboxInput struct {
	Status        string `query:"status"`
	ShowDismissed string `query:"showDismissed"`
	CountOnly     string `query:"countOnly"`
}

// inboxListOutput carries items through a pointer so the count-only
// badge response omits the key entirely, as the mux handler did, while
// ordinary lists always serialize the (possibly empty) array.
type inboxListOutput struct {
	Body struct {
		Items       *[]store.InboxShareItem `json:"items,omitempty"`
		UnreadCount int                     `json:"unreadCount"`
	}
}

// listInbox lists the recipient's received shares, newest first. The
// status filter names one of pending, accepted, declined, canceled, or
// all (default pending); dismissed items leave the list unless
// showDismissed=1. unreadCount covers every unread non-dismissed item so
// the badge survives tab switches.
func (h *Handler) listInbox(ctx context.Context, input *listInboxInput) (*inboxListOutput, error) {
	recipient, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to view your inbox.")
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = store.InboxStatusPending
	}
	switch status {
	case store.InboxStatusPending, store.InboxStatusAccepted, store.InboxStatusDeclined, store.InboxStatusCanceled, "all":
	default:
		return nil, api.SocialProblem(http.StatusBadRequest, "The inbox filter is invalid.")
	}
	showDismissed := input.ShowDismissed == "1" || strings.EqualFold(input.ShowDismissed, "true")
	countOnly := input.CountOnly == "1" || strings.EqualFold(input.CountOnly, "true")
	items, err := h.db.ListInboxItems(recipient)
	if err != nil {
		return nil, storeError(err, "Inbox not found.")
	}
	unread := 0
	filtered := []store.InboxShareItem{}
	for _, item := range items {
		if item.Unread && !item.Dismissed {
			unread++
		}
		if item.Dismissed && !showDismissed {
			continue
		}
		if status != "all" && item.Status != status {
			continue
		}
		filtered = append(filtered, item)
	}
	output := &inboxListOutput{}
	output.Body.UnreadCount = unread
	if countOnly {
		// The badge asks one question. Do not serialize the item list for it.
		return output, nil
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].ReceivedAt > filtered[j].ReceivedAt })
	output.Body.Items = &filtered
	return output, nil
}

type shareBodyInput struct {
	Body shareInput
}

type inboxItemOutput struct {
	Body struct {
		Item store.InboxShareItem `json:"item"`
	}
}

// acceptShare records acceptance and saves one personal copy. Retries
// return the recorded item without minting another copy.
func (h *Handler) acceptShare(ctx context.Context, input *shareBodyInput) (*inboxItemOutput, error) {
	recipient, subject, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to accept shared transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	owner, transactionID, ok := decodeShareInput(input.Body)
	if !ok {
		return nil, api.SocialProblem(http.StatusBadRequest, "The inbox request is invalid.")
	}
	// Accepting seeds the recipient's private model when this is their
	// first financial access, mirroring the shared-copies path. Copies
	// are ordinary recipient rows afterwards.
	if err := h.db.EnsureFinancialUser(recipient, h.issuer, subject); err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Shared transaction storage is temporarily unavailable.")
	}
	item, err := h.db.AcceptInboxShare(recipient, owner, transactionID)
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &inboxItemOutput{}
	output.Body.Item = item
	return output, nil
}

// declineShare records the refusal and withdraws the recipient's own
// direct grant, so they leave the sender's sharing list. Group-audience
// shares keep their grant and the refusal stays recipient-local.
func (h *Handler) declineShare(ctx context.Context, input *shareBodyInput) (*inboxItemOutput, error) {
	recipient, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to decline shared transactions.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	owner, transactionID, ok := decodeShareInput(input.Body)
	if !ok {
		return nil, api.SocialProblem(http.StatusBadRequest, "The inbox request is invalid.")
	}
	item, err := h.db.DeclineInboxShare(recipient, owner, transactionID)
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &inboxItemOutput{}
	output.Body.Item = item
	return output, nil
}

type dismissShareInput struct {
	Body struct {
		Owner         string `json:"owner,omitempty"`
		TransactionID string `json:"transactionId,omitempty"`
		Dismissed     *bool  `json:"dismissed,omitempty"`
	}
}

// dismissShare hides an item without changing its decision, or unhides it
// when dismissed=false. Retries return the recorded item.
func (h *Handler) dismissShare(ctx context.Context, input *dismissShareInput) (*inboxItemOutput, error) {
	recipient, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to manage your inbox.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	owner, err := resourceOwner(strings.TrimSpace(input.Body.Owner))
	if err != nil || strings.TrimSpace(input.Body.TransactionID) == "" {
		return nil, api.SocialProblem(http.StatusBadRequest, "The inbox request is invalid.")
	}
	dismissed := true
	if input.Body.Dismissed != nil {
		dismissed = *input.Body.Dismissed
	}
	item, err := h.db.SetInboxShareDismissed(recipient, owner, strings.TrimSpace(input.Body.TransactionID), dismissed)
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &inboxItemOutput{}
	output.Body.Item = item
	return output, nil
}

type markReadInput struct {
	Body struct {
		Owner         string `json:"owner,omitempty"`
		TransactionID string `json:"transactionId,omitempty"`
		Read          *bool  `json:"read,omitempty"`
	}
}

// markShareRead marks an item read, or unread when read=false. Listing,
// viewing, and deciding never change unread state; only this action does.
func (h *Handler) markShareRead(ctx context.Context, input *markReadInput) (*inboxItemOutput, error) {
	recipient, _, ok := h.caller(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to manage your inbox.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	owner, err := resourceOwner(strings.TrimSpace(input.Body.Owner))
	if err != nil || strings.TrimSpace(input.Body.TransactionID) == "" {
		return nil, api.SocialProblem(http.StatusBadRequest, "The inbox request is invalid.")
	}
	read := true
	if input.Body.Read != nil {
		read = *input.Body.Read
	}
	item, err := h.db.SetInboxShareRead(recipient, owner, strings.TrimSpace(input.Body.TransactionID), read)
	if err != nil {
		return nil, storeError(err, "Shared transaction not found.")
	}
	output := &inboxItemOutput{}
	output.Body.Item = item
	return output, nil
}
