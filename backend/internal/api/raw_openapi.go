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
	// Device authorization also runs outside Huma in the identity service.
	// Describe it here so the generated client and the snapshot cover every
	// request; the DTOs mirror the identity service's exported wire shape.
	for _, route := range []struct {
		id, path      string
		input, output any
	}{
		{"device-start", "/v1/auth/device/start", nil, social.DeviceStart{}},
		{"device-poll", "/v1/auth/device/poll", social.DevicePoll{}, social.DeviceTokens{}},
		{"device-refresh", "/v1/auth/device/refresh", social.DeviceRefresh{}, social.DeviceTokens{}},
	} {
		op := &huma.Operation{
			OperationID: route.id, Method: "POST", Path: route.path,
			Responses: map[string]*huma.Response{
				"200": {Description: "Success"},
				"404": {Description: "Missing resource or unauthorized access"},
			},
		}
		if route.input != nil {
			op.RequestBody = &huma.RequestBody{Required: true, Content: jsonContent(route.input)}
		}
		if route.output != nil {
			op.Responses["200"].Content = jsonContent(route.output)
		}
		spec.AddOperation(op)
	}
	// The Gmail OAuth callback runs outside Huma (a browser GET that 302s
	// to the frontend with the connection outcome). Describe it here so
	// the generated client and the snapshot cover every request.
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
