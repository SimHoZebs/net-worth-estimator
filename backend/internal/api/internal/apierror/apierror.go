// Package apierror is the one API boundary for unexpected internal
// failures: the full error is logged with the request id, and the client
// receives a fixed generic message. Raw store and driver text never
// reaches a response body. Validation failures keep their own messages
// at their call sites and never pass through here.
package apierror

import (
	"context"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/obs"
)

// GenericMessage is the one failure-and-action sentence every internal
// error response carries.
const GenericMessage = "The request could not be completed. Try again."

// Internal logs err with the request id and returns the generic 500.
func Internal(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "request failed",
		"request_id", obs.RequestID(ctx),
		"error", err)
	return huma.Error500InternalServerError(GenericMessage)
}
