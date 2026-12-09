package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

const operationEffectKey = "effect"
const operationEffectCompute = "compute"

// OperationReadOnlyHandlerKey marks operations whose handler enforces the
// read-only kill switch itself. The social handlers (groups, sharing,
// inbox) carry it so their established read-only problem details reach the
// client unchanged; the middleware steps aside only for marked operations
// and every handler behind the mark checks the same switch before writing.
const OperationReadOnlyHandlerKey = "handlerReadOnly"

// readOnlyMiddleware guards matched operations before Huma reads their inputs.
// Mutations are writes by default. Compute operations opt out at registration.
// The outer identity boundary still owns authentication and user permissions.
func readOnlyMiddleware(api huma.API, readOnly bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if !readOnly {
			next(ctx)
			return
		}
		switch ctx.Operation().Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next(ctx)
			return
		}
		if ctx.Operation().Metadata[operationEffectKey] == operationEffectCompute {
			next(ctx)
			return
		}
		if ctx.Operation().Metadata[OperationReadOnlyHandlerKey] == true {
			next(ctx)
			return
		}
		_ = huma.WriteErr(api, ctx, http.StatusForbidden, "server is read-only")
	}
}
