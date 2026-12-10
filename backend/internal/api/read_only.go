package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
)

// OperationReadOnlyHandlerKey marks operations whose handler enforces the
// read-only kill switch itself. The social handlers (groups, sharing,
// inbox) carry it so their established read-only problem details reach the
// client unchanged; the middleware steps aside only for marked operations
// and every handler behind the mark checks the same switch before writing.
const OperationReadOnlyHandlerKey = "handlerReadOnly"

// operationEffect resolves one registered operation's shared effect
// classification (see authorization.EffectForOperation): the effect
// recorded at registration wins, otherwise the method default applies.
func operationEffect(op *huma.Operation) authorization.Effect {
	return authorization.EffectForOperation(op.Method, op.Metadata[authorization.OperationEffectKey])
}

func handlerEnforcesReadOnly(op *huma.Operation) bool {
	return op.Metadata[OperationReadOnlyHandlerKey] == true
}

// readOnlyMiddleware guards matched operations before Huma reads their
// inputs. Write operations are rejected in read-only mode; read and
// compute operations pass. The outer identity boundary still owns
// authentication and user permissions.
func readOnlyMiddleware(api huma.API, readOnly bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if !readOnly {
			next(ctx)
			return
		}
		op := ctx.Operation()
		if handlerEnforcesReadOnly(op) {
			next(ctx)
			return
		}
		if operationEffect(op) == authorization.EffectWrite {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "server is read-only")
			return
		}
		next(ctx)
	}
}

// writePermissionMiddleware enforces the per-user write callback from the
// same shared classification: write operations require CanWrite, while
// read and compute operations (including the safe-spending preview and
// the projection computes) pass for read-only-permission users. It is
// the single in-router write check, replacing per-handler duplicates.
// Handler-marked social operations keep their own handler checks.
func writePermissionMiddleware(api huma.API, canWrite func(context.Context) bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if canWrite == nil {
			next(ctx)
			return
		}
		op := ctx.Operation()
		if handlerEnforcesReadOnly(op) {
			next(ctx)
			return
		}
		if operationEffect(op) == authorization.EffectWrite && !canWrite(ctx.Context()) {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Write permission is required")
			return
		}
		next(ctx)
	}
}
