package api

import (
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	social "github.com/simhozebs/net-worth-estimator/backend/internal/api/socialcontracts"
	authcontract "github.com/simhozebs/net-worth-estimator/backend/internal/identity/contracts"
)

// These identity routes run outside Huma. Describe
// their wire contracts here so the same generated client covers every request.
func modelRawRoutes(api huma.API) {
	spec := api.OpenAPI()
	registry := spec.Components.Schemas
	jsonContent := func(value any) map[string]*huma.MediaType {
		return map[string]*huma.MediaType{"application/json": {Schema: registry.Schema(reflect.TypeOf(value), true, "")}}
	}
	for _, route := range []struct {
		id, method, path string
		input, output    any
	}{
		{"get-auth-session", "GET", "/v1/auth/session", nil, authcontract.SessionResponse{}},
		{"logout", "POST", "/v1/auth/logout", nil, authcontract.LogoutResponse{}},
		{"get-account-profile", "GET", "/v1/auth/profile", nil, authcontract.AccountProfile{}},
		{"update-account-profile", "PATCH", "/v1/auth/profile", authcontract.AccountProfileUpdate{}, authcontract.AccountProfile{}},
		{"change-account-password", "POST", "/v1/auth/change-password", authcontract.AccountPasswordChange{}, authcontract.AccountPasswordChanged{}},
		{"list-account-sessions", "GET", "/v1/auth/sessions", nil, authcontract.AccountSessions{}},
		{"revoke-account-session", "DELETE", "/v1/auth/sessions", nil, authcontract.AccountSessionRevoked{}},
	} {
		op := &huma.Operation{
			OperationID: route.id, Method: route.method, Path: route.path,
			Responses: map[string]*huma.Response{"200": {Description: "Success"}},
		}
		if route.input != nil {
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonContent(route.input)}
		}
		if route.output != nil {
			op.Responses["200"].Content = jsonContent(route.output)
		}
		if route.id == "revoke-account-session" {
			op.Parameters = []*huma.Param{{Name: "id", In: "query", Required: true, Schema: &huma.Schema{Type: "string"}}}
		}
		spec.AddOperation(op)
	}
	// Catalog logos are raw routes so a browser <img> can fetch them without
	// a resource header. Describe them here for the generated client and the
	// checked-in OpenAPI snapshot. Only manifest keys exist on these paths.
	spec.AddOperation(&huma.Operation{
		OperationID: "get-business-logo",
		Method:      "GET",
		Path:        "/v1/assets/business-logos/{key}",
		Parameters: []*huma.Param{
			{Name: "key", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}},
		},
		Responses: map[string]*huma.Response{
			"302": {Description: "Redirect to the immutable catalog asset path"},
			"404": {Description: "Key outside the curated catalog"},
		},
	})
	spec.AddOperation(&huma.Operation{
		OperationID: "get-business-logo-version",
		Method:      "GET",
		Path:        "/v1/assets/business-logos/{key}/{version}",
		Parameters: []*huma.Param{
			{Name: "key", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}},
			{Name: "version", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}},
		},
		Responses: map[string]*huma.Response{
			"200": {Description: "Curated catalog logo", Content: map[string]*huma.MediaType{
				"image/svg+xml": {Schema: &huma.Schema{Type: "string", Format: "binary"}},
				"image/png":     {Schema: &huma.Schema{Type: "string", Format: "binary"}},
			}},
			"304": {Description: "Unchanged catalog asset"},
			"404": {Description: "Key or version outside the curated catalog"},
		},
	})
	// The Gmail OAuth callback runs outside Huma (a browser GET that 302s
	// to the frontend with the connection outcome). Describe it here so
	// the generated client and the snapshot cover every request.
	registerSocialRoutes(api)
	spec.AddOperation(&huma.Operation{
		OperationID: "gmail-oauth-callback",
		Method:      "GET",
		Path:        "/v1/integrations/gmail/callback",
		Parameters: []*huma.Param{
			{Name: "code", In: "query", Required: false, Schema: &huma.Schema{Type: "string"}},
			{Name: "state", In: "query", Required: false, Schema: &huma.Schema{Type: "string"}},
		},
		Responses: map[string]*huma.Response{"302": {Description: "Redirect to the frontend with gmail=connected or gmail=error"}},
	})
}

// registerSocialRoutes describes routes served outside Huma. The DTOs mirror
// the handlers' actual wire shapes; no handler behavior, status code, or
// authorization check is changed here. 404 and 409 are documented as
// outcomes only, so the catalog never enumerates hidden resources.
func registerSocialRoutes(api huma.API) {
	spec := api.OpenAPI()
	registry := spec.Components.Schemas
	jsonContent := func(value any) map[string]*huma.MediaType {
		return map[string]*huma.MediaType{"application/json": {Schema: registry.Schema(reflect.TypeOf(value), true, "")}}
	}
	// These mutations keep their existing 409 contract for repeated or
	// conflicting requests; documenting it never changes the handlers.
	conflicting := map[string]bool{
		"accept-invite":              true,
		"create-invite":              true,
		"set-sharing-policy":         true,
		"grant-shared-transaction":   true,
		"exclude-shared-transaction": true,
		"accept-inbox-share":         true,
		"decline-inbox-share":        true,
	}
	add := func(id, method, path string, input, output any, params ...string) {
		op := &huma.Operation{
			OperationID: id,
			Method:      method,
			Path:        path,
			Responses: map[string]*huma.Response{
				"200": {Description: "Success"},
				"404": {Description: "Missing resource or unauthorized access"},
			},
		}
		if input != nil {
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonContent(input)}
		}
		if output != nil {
			op.Responses["200"].Content = jsonContent(output)
		}
		if conflicting[id] {
			op.Responses["409"] = &huma.Response{Description: "Conflict with the current server state"}
		}
		for _, name := range params {
			op.Parameters = append(op.Parameters, &huma.Param{
				Name: name, In: "path", Required: true, Schema: &huma.Schema{Type: "string"},
			})
		}
		spec.AddOperation(op)
	}
	// Groups.
	add("list-groups", "GET", "/v1/groups", nil, social.GroupList{})
	add("create-group", "POST", "/v1/groups", social.CreateGroup{}, social.GroupWrite{})
	add("get-group", "GET", "/v1/groups/{groupId}", nil, social.GroupDetail{}, "groupId")
	add("update-group", "PATCH", "/v1/groups/{groupId}", social.UpdateGroup{}, social.GroupWrite{}, "groupId")
	add("delete-group", "DELETE", "/v1/groups/{groupId}", nil, social.DeletedGroup{}, "groupId")
	add("leave-group", "POST", "/v1/groups/{groupId}/leave", nil, social.LeftGroup{}, "groupId")
	add("list-invites", "GET", "/v1/groups/{groupId}/invites", nil, social.InviteList{}, "groupId")
	add("create-invite", "POST", "/v1/groups/{groupId}/invites", social.CreateInvite{}, social.InviteWrite{}, "groupId")
	add("revoke-invite", "DELETE", "/v1/groups/{groupId}/invites/{inviteId}", nil, social.RevokedInvite{}, "groupId", "inviteId")
	add("list-members", "GET", "/v1/groups/{groupId}/members", nil, social.MemberList{}, "groupId")
	add("update-member-role", "PATCH", "/v1/groups/{groupId}/members/{accountId}", social.UpdateMemberRole{}, social.UpdatedMember{}, "groupId", "accountId")
	add("remove-member", "DELETE", "/v1/groups/{groupId}/members/{accountId}", nil, social.RemovedMember{}, "groupId", "accountId")
	add("accept-invite", "POST", "/v1/invites/accept", social.AcceptInvite{}, social.GroupWrite{})

	// Sharing. Request IDs preserve mutation idempotency on the wire.
	add("get-sharing-policy", "GET", "/v1/shared/policies/{groupId}", nil, social.PolicyOutput{}, "groupId")
	add("set-sharing-policy", "PUT", "/v1/shared/policies/{groupId}", social.PolicyInput{}, social.PolicyOutput{}, "groupId")
	add("preview-sharing-policy", "POST", "/v1/shared/policies/{groupId}/preview", social.PreviewInput{}, social.PreviewOutput{}, "groupId")
	add("list-sharing-grants", "GET", "/v1/shared/grants", nil, social.GrantList{})
	add("grant-shared-transaction", "POST", "/v1/shared/grants", social.GrantRequest{}, social.GrantOutput{})
	add("revoke-shared-transaction", "DELETE", "/v1/shared/grants", social.GrantRequest{}, social.RevokedGrant{})
	add("exclude-shared-transaction", "POST", "/v1/shared/exclusions", social.GrantRequest{}, social.ExclusionOutput{})
	add("remove-shared-exclusion", "DELETE", "/v1/shared/exclusions", social.GrantRequest{}, social.RemovedExclusion{})

	// Inbox.
	add("list-inbox", "GET", "/v1/inbox", nil, social.InboxList{})
	add("accept-inbox-share", "POST", "/v1/inbox/shares/accept", social.InboxMutation{}, social.InboxItemOutput{})
	add("decline-inbox-share", "POST", "/v1/inbox/shares/decline", social.InboxMutation{}, social.InboxItemOutput{})
	add("dismiss-inbox-share", "POST", "/v1/inbox/shares/dismiss", social.InboxMutation{}, social.InboxItemOutput{})
	add("mark-inbox-share-read", "POST", "/v1/inbox/shares/read", social.InboxMutation{}, social.InboxItemOutput{})

	// Device authorization.
	add("device-start", "POST", "/v1/auth/device/start", nil, social.DeviceStart{})
	add("device-poll", "POST", "/v1/auth/device/poll", social.DevicePoll{}, social.DeviceTokens{})
	add("device-refresh", "POST", "/v1/auth/device/refresh", social.DeviceRefresh{}, social.DeviceTokens{})
}
