// Package groups serves social user groups over HTTP.
// Groups never touch financial plans. Membership is enforced here from
// application tables. Only authenticated subjects may call these routes.
//
// Status contract: unknown groups or members report 404 (store.ErrNotFound),
// including reads by non-members so membership is not enumerable. Denied
// actions by members report 403 (store.ErrGroupForbidden); privileged
// reads such as invite listing deny under-privileged members with 403.
// Rejected input reports 400 (store.ErrGroupInvalid, message safe to show),
// and anything else reports 503 without leaking internals.
//
// Handlers register on the plan API's Huma router through Register (the
// composition root supplies Handler values over the application database)
// and enforce the read-only kill switch themselves so the established
// problem details below reach the client unchanged. Routes builds a
// standalone Huma router for embedders and tests.
package groups

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

// Config carries transport policy shared with the plan API. Groups obey the
// global read-only kill switch: no exemption.
type Config struct {
	AllowedOrigins []string
	ReadOnly       bool
}

type database interface {
	EnsureGroupUser(issuer, subject string) (string, error)
	TouchMemberDisplay(userID, displayName string)
	ListGroupsForUser(userID string) ([]store.Group, error)
	CreateGroup(userID, name, displayName string) (store.Group, error)
	GetGroup(groupID, userID string) (store.Group, error)
	ListGroupMembers(groupID, userID string) ([]store.GroupMember, error)
	RenameGroup(groupID, userID, name string) error
	DeleteGroup(groupID, userID string) error
	LeaveGroup(groupID, userID string) error
	UpdateMemberRole(groupID, callerID, targetID, role string) error
	RemoveMember(groupID, callerID, targetID string) error
	ListInvites(groupID, userID string) ([]store.GroupInvite, error)
	CreateInvite(groupID, userID string, maxUses int, ttl time.Duration) (store.GroupInvite, string, error)
	RevokeInvite(groupID, inviteID, userID string) error
	AcceptInvite(code, userID, displayName string) (store.Group, error)
}

// Handler routes group requests. The identity middleware supplies Principal.
type Handler struct {
	db       database
	issuer   string
	readOnly bool
	origins  []string
}

func New(db database, issuer string, config Config) *Handler {
	return &Handler{db: db, issuer: issuer, readOnly: config.ReadOnly, origins: config.AllowedOrigins}
}

// Routes builds a standalone router serving the group operations with the
// shared CORS enforcement and panic recovery. Production mounts Register
// on the plan API router instead, which owns CORS and the OpenAPI spec.
func (h *Handler) Routes() http.Handler {
	router := chi.NewRouter()
	router.Use(middleware.Recoverer)
	config := huma.DefaultConfig("Net Worth Estimator API", "1.0.0")
	humaAPI := humachi.New(router, config)
	h.Register(humaAPI)
	return api.CORSMiddleware(h.origins)(router)
}

// Register adds every group operation to the given Huma API. Request
// fields stay optional at the transport layer so domain validation in the
// store keeps its established 400 contract.
func (h *Handler) Register(humaAPI huma.API) {
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, DefaultStatus: status,
			Metadata: map[string]any{api.OperationReadOnlyHandlerKey: true},
		}
	}
	huma.Register(humaAPI, op("list-groups", "GET", "/v1/groups", "List the caller's groups", http.StatusOK), h.listGroups)
	huma.Register(humaAPI, op("create-group", "POST", "/v1/groups", "Create a group", http.StatusCreated), h.createGroup)
	huma.Register(humaAPI, op("get-group", "GET", "/v1/groups/{groupId}", "Read one group and its members", http.StatusOK), h.getGroup)
	huma.Register(humaAPI, op("update-group", "PATCH", "/v1/groups/{groupId}", "Rename a group", http.StatusOK), h.updateGroup)
	huma.Register(humaAPI, op("delete-group", "DELETE", "/v1/groups/{groupId}", "Delete a group", http.StatusOK), h.deleteGroup)
	huma.Register(humaAPI, op("leave-group", "POST", "/v1/groups/{groupId}/leave", "Leave a group", http.StatusOK), h.leaveGroup)
	huma.Register(humaAPI, op("list-invites", "GET", "/v1/groups/{groupId}/invites", "List a group's invites", http.StatusOK), h.listInvites)
	huma.Register(humaAPI, op("create-invite", "POST", "/v1/groups/{groupId}/invites", "Create a group invite", http.StatusCreated), h.createInvite)
	huma.Register(humaAPI, op("revoke-invite", "DELETE", "/v1/groups/{groupId}/invites/{inviteId}", "Revoke a group invite", http.StatusOK), h.revokeInvite)
	huma.Register(humaAPI, op("list-members", "GET", "/v1/groups/{groupId}/members", "List a group's members", http.StatusOK), h.listMembers)
	huma.Register(humaAPI, op("update-member-role", "PATCH", "/v1/groups/{groupId}/members/{accountId}", "Change a member's role", http.StatusOK), h.updateMemberRole)
	huma.Register(humaAPI, op("remove-member", "DELETE", "/v1/groups/{groupId}/members/{accountId}", "Remove a group member", http.StatusOK), h.removeMember)
	huma.Register(humaAPI, op("accept-invite", "POST", "/v1/invites/accept", "Join a group with an invite code", http.StatusOK), h.acceptInvite)
}

func subjectName(ctx context.Context) (string, string, bool) {
	subject := identity.Subject(ctx)
	if subject == "" {
		return "", "", false
	}
	// Issuer is server config. Display name comes from the session principal.
	name := identity.Name(ctx)
	return subject, name, true
}

// storeError maps store results to the status contract. notFound names the
// missing resource for 404s. Validation messages are safe to show;
// anything else becomes a generic 503 without internals.
func storeError(err error, notFound string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrGroupForbidden):
		return api.SocialProblem(http.StatusForbidden, "This action is not permitted in this group.")
	case errors.Is(err, store.ErrNotFound), store.IsNotFound(err):
		return api.SocialProblem(http.StatusNotFound, notFound)
	case errors.Is(err, store.ErrGroupInvalid):
		return api.SocialProblem(http.StatusBadRequest, strings.TrimPrefix(err.Error(), "invalid group request: "))
	default:
		return api.SocialProblem(http.StatusServiceUnavailable, "Group storage is temporarily unavailable.")
	}
}

func (h *Handler) ensureUser(subject string) (string, error) {
	return h.db.EnsureGroupUser(h.issuer, subject)
}

// locked rejects state-changing requests while the server is read-only,
// mirroring the plan API kill switch.
func (h *Handler) locked() error {
	if h.readOnly {
		return api.SocialProblem(http.StatusForbidden, "The server is read-only. Groups cannot be changed right now.")
	}
	return nil
}

// groupUser resolves the caller for group-resource operations and touches
// the member display name, mirroring the order the mux handlers used.
func (h *Handler) groupUser(ctx context.Context) (string, string, string, error) {
	subject, name, ok := subjectName(ctx)
	if !ok {
		return "", "", "", api.SocialProblem(http.StatusUnauthorized, "Sign in to manage groups.")
	}
	user, err := h.ensureUser(subject)
	if err != nil {
		return "", "", "", api.SocialProblem(http.StatusServiceUnavailable, "Group storage is temporarily unavailable.")
	}
	h.db.TouchMemberDisplay(user, name)
	return user, name, subject, nil
}

type groupListOutput struct {
	Body struct {
		Groups []store.Group `json:"groups"`
	}
}

type groupOutput struct {
	Body struct {
		Group store.Group `json:"group"`
	}
}

type groupDetailOutput struct {
	Body struct {
		Group   store.Group         `json:"group"`
		Members []store.GroupMember `json:"members"`
	}
}

type memberListOutput struct {
	Body struct {
		Members []store.GroupMember `json:"members"`
	}
}

type inviteListOutput struct {
	Body struct {
		Invites []store.GroupInvite `json:"invites"`
	}
}

type inviteWriteOutput struct {
	Body struct {
		Invite store.GroupInvite `json:"invite"`
		Code   string            `json:"code"`
	}
}

type nameInput struct {
	Body struct {
		Name string `json:"name,omitempty"`
	}
}

type groupPath struct {
	GroupID string `path:"groupId"`
}

func (h *Handler) listGroups(ctx context.Context, _ *struct{}) (*groupListOutput, error) {
	subject, name, ok := subjectName(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to manage groups.")
	}
	user, err := h.ensureUser(subject)
	if err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Group storage is temporarily unavailable.")
	}
	h.db.TouchMemberDisplay(user, name)
	groups, err := h.db.ListGroupsForUser(user)
	if err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Groups could not be loaded.")
	}
	output := &groupListOutput{}
	output.Body.Groups = groups
	return output, nil
}

func (h *Handler) createGroup(ctx context.Context, input *nameInput) (*groupOutput, error) {
	subject, name, ok := subjectName(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to manage groups.")
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	user, err := h.ensureUser(subject)
	if err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Group storage is temporarily unavailable.")
	}
	group, err := h.db.CreateGroup(user, input.Body.Name, name)
	if err != nil {
		return nil, storeError(err, "Group not found.")
	}
	output := &groupOutput{}
	output.Body.Group = group
	return output, nil
}

func (h *Handler) getGroup(ctx context.Context, input *groupPath) (*groupDetailOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	group, err := h.db.GetGroup(input.GroupID, user)
	if err != nil {
		return nil, storeError(err, "Group not found.")
	}
	members, err := h.db.ListGroupMembers(input.GroupID, user)
	if err != nil {
		return nil, storeError(err, "Group not found.")
	}
	output := &groupDetailOutput{}
	output.Body.Group = group
	output.Body.Members = members
	return output, nil
}

type updateGroupInput struct {
	GroupID string `path:"groupId"`
	Body    struct {
		Name string `json:"name,omitempty"`
	}
}

func (h *Handler) updateGroup(ctx context.Context, input *updateGroupInput) (*groupOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	if err := h.db.RenameGroup(input.GroupID, user, input.Body.Name); err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners and admins may rename this group.")
		}
		return nil, storeError(err, "Group not found.")
	}
	group, err := h.db.GetGroup(input.GroupID, user)
	if err != nil {
		return nil, storeError(err, "Group not found.")
	}
	output := &groupOutput{}
	output.Body.Group = group
	return output, nil
}

type deletedGroupOutput struct {
	Body struct {
		Deleted string `json:"deleted"`
	}
}

func (h *Handler) deleteGroup(ctx context.Context, input *groupPath) (*deletedGroupOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	if err := h.db.DeleteGroup(input.GroupID, user); err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners may delete this group.")
		}
		return nil, storeError(err, "Group not found.")
	}
	output := &deletedGroupOutput{}
	output.Body.Deleted = input.GroupID
	return output, nil
}

type leftGroupOutput struct {
	Body struct {
		Left string `json:"left"`
	}
}

func (h *Handler) leaveGroup(ctx context.Context, input *groupPath) (*leftGroupOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	if err := h.db.LeaveGroup(input.GroupID, user); err != nil {
		return nil, storeError(err, "Group not found.")
	}
	output := &leftGroupOutput{}
	output.Body.Left = input.GroupID
	return output, nil
}

func (h *Handler) listMembers(ctx context.Context, input *groupPath) (*memberListOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	members, err := h.db.ListGroupMembers(input.GroupID, user)
	if err != nil {
		return nil, storeError(err, "Group not found.")
	}
	output := &memberListOutput{}
	output.Body.Members = members
	return output, nil
}

type memberPath struct {
	GroupID   string `path:"groupId"`
	AccountID string `path:"accountId"`
}

type updateMemberRoleInput struct {
	GroupID   string `path:"groupId"`
	AccountID string `path:"accountId"`
	Body      struct {
		Role string `json:"role,omitempty"`
	}
}

type updatedMemberOutput struct {
	Body struct {
		Updated string `json:"updated"`
	}
}

func (h *Handler) updateMemberRole(ctx context.Context, input *updateMemberRoleInput) (*updatedMemberOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	// Target is a user ID like user:<hex>. Resolve is unnecessary:
	// callers copy it from the member list.
	if err := h.db.UpdateMemberRole(input.GroupID, user, input.AccountID, input.Body.Role); err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners may change roles.")
		}
		return nil, storeError(err, "Member not found.")
	}
	output := &updatedMemberOutput{}
	output.Body.Updated = input.AccountID
	return output, nil
}

type removedMemberOutput struct {
	Body struct {
		Removed string `json:"removed"`
	}
}

func (h *Handler) removeMember(ctx context.Context, input *memberPath) (*removedMemberOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	if err := h.db.RemoveMember(input.GroupID, user, input.AccountID); err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "You may not remove this member.")
		}
		return nil, storeError(err, "Member not found.")
	}
	output := &removedMemberOutput{}
	output.Body.Removed = input.AccountID
	return output, nil
}

func (h *Handler) listInvites(ctx context.Context, input *groupPath) (*inviteListOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	invites, err := h.db.ListInvites(input.GroupID, user)
	if err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners and admins may view invites.")
		}
		return nil, storeError(err, "Group not found.")
	}
	output := &inviteListOutput{}
	output.Body.Invites = invites
	return output, nil
}

type createInviteInput struct {
	GroupID string `path:"groupId"`
	Body    struct {
		MaxUses int `json:"maxUses,omitempty"`
		TTLDays int `json:"ttlDays,omitempty"`
	}
}

func (h *Handler) createInvite(ctx context.Context, input *createInviteInput) (*inviteWriteOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	maxUses := input.Body.MaxUses
	if maxUses == 0 {
		maxUses = 1
	}
	ttlDays := input.Body.TTLDays
	if ttlDays == 0 {
		ttlDays = 7
	}
	invite, code, err := h.db.CreateInvite(input.GroupID, user, maxUses, time.Duration(ttlDays)*24*time.Hour)
	if err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners and admins may invite.")
		}
		return nil, storeError(err, "Group not found.")
	}
	output := &inviteWriteOutput{}
	output.Body.Invite = invite
	output.Body.Code = code
	return output, nil
}

type invitePath struct {
	GroupID  string `path:"groupId"`
	InviteID string `path:"inviteId"`
}

type revokedInviteOutput struct {
	Body struct {
		Revoked string `json:"revoked"`
	}
}

func (h *Handler) revokeInvite(ctx context.Context, input *invitePath) (*revokedInviteOutput, error) {
	user, _, _, err := h.groupUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.locked(); err != nil {
		return nil, err
	}
	if err := h.db.RevokeInvite(input.GroupID, input.InviteID, user); err != nil {
		if errors.Is(err, store.ErrGroupForbidden) {
			return nil, api.SocialProblem(http.StatusForbidden, "Only owners and admins may revoke invites.")
		}
		return nil, storeError(err, "Invite not found.")
	}
	output := &revokedInviteOutput{}
	output.Body.Revoked = input.InviteID
	return output, nil
}

type acceptInviteInput struct {
	Body struct {
		Code string `json:"code,omitempty"`
	}
}

func (h *Handler) acceptInvite(ctx context.Context, input *acceptInviteInput) (*groupOutput, error) {
	if err := h.locked(); err != nil {
		return nil, err
	}
	subject, name, ok := subjectName(ctx)
	if !ok {
		return nil, api.SocialProblem(http.StatusUnauthorized, "Sign in to join a group.")
	}
	user, err := h.ensureUser(subject)
	if err != nil {
		return nil, api.SocialProblem(http.StatusServiceUnavailable, "Group storage is temporarily unavailable.")
	}
	group, err := h.db.AcceptInvite(input.Body.Code, user, name)
	if err != nil {
		return nil, storeError(err, "Invite not found.")
	}
	output := &groupOutput{}
	output.Body.Group = group
	return output, nil
}
