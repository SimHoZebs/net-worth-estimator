package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
)

// OperationReadOnlyDetailKey carries one operation's read-only problem
// detail in registration metadata. The social handlers (groups, sharing,
// inbox) set it on their write operations so the read-only middleware
// renders their established social problem shape and detail instead of
// the generic plan-API message. Its presence also marks the operation
// as social-shaped for the write-permission middleware.
const OperationReadOnlyDetailKey = "readOnlyDetail"

// operationEffect resolves one registered operation's shared effect
// classification (see authorization.EffectForOperation): the effect
// recorded at registration wins, otherwise the method default applies.
func operationEffect(op *huma.Operation) authorization.Effect {
	return authorization.EffectForOperation(op.Method, op.Metadata[authorization.OperationEffectKey])
}

// socialReadOnlyDetail returns the operation's registered social
// read-only detail, if it carries one.
func socialReadOnlyDetail(op *huma.Operation) (string, bool) {
	detail, ok := op.Metadata[OperationReadOnlyDetailKey].(string)
	return detail, ok && detail != ""
}

// writeSocialProblem renders one social-shaped 403 problem (status,
// title, detail) for a middleware rejection.
func writeSocialProblem(ctx huma.Context, detail string) {
	body, err := json.Marshal(SocialProblem(http.StatusForbidden, detail))
	if err != nil {
		return
	}
	ctx.SetHeader("Content-Type", "application/problem+json")
	ctx.SetStatus(http.StatusForbidden)
	_, _ = ctx.BodyWriter().Write(body)
}

// readOnlyMiddleware guards matched operations before Huma reads their
// inputs. Every write operation is rejected in read-only mode; read and
// compute operations pass. Social operations render their registered
// problem detail. The outer identity boundary still owns authentication
// and user permissions.
func readOnlyMiddleware(api huma.API, readOnly bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if !readOnly {
			next(ctx)
			return
		}
		op := ctx.Operation()
		if operationEffect(op) == authorization.EffectWrite {
			if detail, social := socialReadOnlyDetail(op); social {
				writeSocialProblem(ctx, detail)
				return
			}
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
// the single in-router write check for every operation, social writes
// included; social operations render the social problem shape.
func writePermissionMiddleware(api huma.API, canWrite func(context.Context) bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if canWrite == nil {
			next(ctx)
			return
		}
		op := ctx.Operation()
		if operationEffect(op) == authorization.EffectWrite && !canWrite(ctx.Context()) {
			if _, social := socialReadOnlyDetail(op); social {
				writeSocialProblem(ctx, "Write permission is required")
				return
			}
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Write permission is required")
			return
		}
		next(ctx)
	}
}
