package authorization

import (
	"net/http"
	"strings"
)

// Effect classifies one operation by what it does to stored state. It is
// the single classification shared by operation registration (Huma
// metadata), the read-only kill-switch middleware, the per-user write
// check in the API constructor, and the identity boundary's
// method/path action mapping. A classification deviation from the HTTP
// method default (a computing POST, the Gmail auth-url GET) is recorded
// at registration and mirrored in EffectForRequest below; the contract
// test in the api package enumerates registered operations and fails
// when the two disagree.
type Effect string

const (
	EffectRead    Effect = "read"
	EffectCompute Effect = "compute"
	EffectWrite   Effect = "write"
)

// OperationEffectKey is the Huma operation metadata key carrying an
// operation's Effect.
const OperationEffectKey = "effect"

// Action maps an effect to its Casbin action string: reads need read
// permission, computes need project permission, and writes need write
// permission. Unknown effects fail closed to write.
func (effect Effect) Action() string {
	switch effect {
	case EffectRead:
		return Read
	case EffectCompute:
		return Project
	default:
		return Write
	}
}

// ComputePaths are the POST operations that compute without storing
// anything, so they need only project permission like the projection
// endpoints. Every other POST is a write.
var ComputePaths = map[string]bool{
	"/v1/position":                      true,
	"/v1/projections/deterministic":     true,
	"/v1/projections/stochastic":        true,
	"/v1/flows":                         true,
	"/v1/safe-spending-summary/preview": true,
}

// GmailAuthURLPath is the consent-issuance GET: it stores OAuth pending
// state, so it is a write despite its method.
const GmailAuthURLPath = "/v1/integrations/gmail/auth-url"

// EffectForRequest classifies a raw HTTP request (method and concrete
// path) the way the identity boundary sees it, before Huma routing. It
// mirrors the registered operation effects: compute POSTs and the Gmail
// auth-url GET are the only deviations from the method default.
func EffectForRequest(method, path string) Effect {
	if method == http.MethodPost && ComputePaths[path] {
		return EffectCompute
	}
	// The sharing-policy preview counts exposure without persisting
	// anything, like the safe-spending preview. Its path carries a
	// group id segment, so it matches by shape rather than exact path;
	// the sharing registration declares the same compute effect.
	if method == http.MethodPost && isSharingPolicyPreviewPath(path) {
		return EffectCompute
	}
	if method == http.MethodGet && path == GmailAuthURLPath {
		return EffectWrite
	}
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return EffectRead
	default:
		return EffectWrite
	}
}

// EffectForOperation resolves a registered operation's classification:
// the explicit effect recorded at registration wins, and operations
// without one take the method default (safe methods read, everything
// else write).
func EffectForOperation(method string, registered any) Effect {
	switch effect := registered.(type) {
	case Effect:
		switch effect {
		case EffectRead, EffectCompute, EffectWrite:
			return effect
		}
	case string:
		switch Effect(effect) {
		case EffectRead, EffectCompute, EffectWrite:
			return Effect(effect)
		}
	}
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return EffectRead
	default:
		return EffectWrite
	}
}

// isSharingPolicyPreviewPath matches exactly /v1/shared/policies/{groupId}/preview
// with one non-empty, slash-free group segment, so a future nested route under
// the same prefix keeps its write effect.
func isSharingPolicyPreviewPath(path string) bool {
	rest, ok := strings.CutPrefix(path, "/v1/shared/policies/")
	if !ok {
		return false
	}
	group, ok := strings.CutSuffix(rest, "/preview")
	return ok && group != "" && !strings.Contains(group, "/")
}
