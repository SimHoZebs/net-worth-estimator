package sync

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
)

type syncOutput struct {
	Body struct{}
}

// retryAfterHeader converts a wait duration to a Retry-After header value,
// rounding up to whole seconds with a one-second floor so "0" never tells a
// hammering client to retry immediately.
func retryAfterHeader(wait time.Duration) http.Header {
	seconds := int64(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	return http.Header{"Retry-After": []string{strconv.FormatInt(seconds, 10)}}
}

func tooManyRequests(wait time.Duration, message string) error {
	return huma.ErrorWithHeaders(
		huma.Error429TooManyRequests(message),
		retryAfterHeader(wait),
	)
}

func (s *handler) triggerSync(ctx context.Context, _ *struct{}) (*syncOutput, error) {
	if s.runner == nil || !s.runner.IsConfigured() {
		return nil, huma.Error503ServiceUnavailable("simplefin sync is not configured")
	}
	err := s.runner.Trigger(ctx)
	if err != nil {
		var notConfigured *simplefin.NotConfiguredError
		if errors.As(err, &notConfigured) {
			return nil, huma.Error503ServiceUnavailable("simplefin sync is not configured")
		}
		var tooSoon *simplefin.TooSoonError
		if errors.As(err, &tooSoon) {
			return nil, tooManyRequests(tooSoon.RetryAfter, tooSoon.Error())
		}
		var rateLimited *simplefin.RateLimitedError
		if errors.As(err, &rateLimited) {
			wait := rateLimited.RetryAfter
			if wait <= 0 {
				wait = simplefin.DefaultRateLimitCooldown
			}
			return nil, tooManyRequests(wait, rateLimited.Error())
		}
		var inProgress *simplefin.InProgressError
		if errors.As(err, &inProgress) {
			return nil, huma.Error409Conflict(inProgress.Error())
		}
		var auth *simplefin.AuthError
		if errors.As(err, &auth) {
			return nil, huma.Error403Forbidden(auth.Error())
		}
		var payment *simplefin.PaymentRequiredError
		if errors.As(err, &payment) {
			return nil, huma.Error402PaymentRequired(payment.Error())
		}
		var protocol *simplefin.ProtocolErrorsError
		if errors.As(err, &protocol) {
			return nil, huma.Error502BadGateway(protocol.Error())
		}
		return nil, apierror.Internal(ctx, err)
	}
	return &syncOutput{}, nil
}

type syncCredentialBody struct {
	Configured bool `json:"configured"`
	// BridgeHost names the Bridge host for display. Never the secret.
	BridgeHost string `json:"bridgeHost,omitempty"`
	// UpdatedAt is the RFC3339 connection time, omitted when unconfigured.
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type syncCredentialOutput struct {
	Body syncCredentialBody
}

type syncCredentialInput struct {
	Body struct {
		// SetupToken is the pasted base64 SimpleFIN setup token. The server
		// claims it once and stores the resulting Access URL.
		SetupToken string `json:"setupToken,omitempty"`
		// AccessURL is an already-claimed Bridge Access URL paste fallback.
		AccessURL string `json:"accessUrl,omitempty"`
	}
}

func (s *handler) getSyncCredential(ctx context.Context, _ *struct{}) (*syncCredentialOutput, error) {
	credential, err := s.store.GetSyncCredential()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	body := syncCredentialBody{Configured: credential.AccessURL != ""}
	if body.Configured {
		body.BridgeHost = credential.BridgeHost
		body.UpdatedAt = credential.UpdatedAt
	}
	return &syncCredentialOutput{Body: body}, nil
}

// connectSyncCredential stores a user-scoped Bridge key. Like account links,
// the credential belongs to the calling user and that user's own runner
// consumes it.
func (s *handler) connectSyncCredential(ctx context.Context, input *syncCredentialInput) (*syncCredentialOutput, error) {
	setupToken := strings.TrimSpace(input.Body.SetupToken)
	accessURL := strings.TrimSpace(input.Body.AccessURL)
	if (setupToken == "") == (accessURL == "") {
		return nil, huma.Error400BadRequest("provide exactly one of setupToken or accessUrl")
	}
	// Detect the initial connection before storing: only a first-ever key
	// earns one automatic sync. A rotation stays manual so a recent trigger
	// or blackout is not forced through twice.
	var wasInitial bool
	if previous, err := s.store.GetSyncCredential(); err == nil {
		wasInitial = previous.AccessURL == ""
	}
	if setupToken != "" {
		claimURL, err := simplefin.DecodeSetupToken(setupToken)
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		claimed, err := simplefin.ClaimAccessURL(ctx, nil, claimURL)
		if err != nil {
			var used *simplefin.ClaimUsedError
			if errors.As(err, &used) {
				return nil, huma.Error400BadRequest(used.Error())
			}
			return nil, huma.Error502BadGateway(err.Error())
		}
		accessURL = claimed
	} else if _, err := simplefin.ParseAccessURL(accessURL); err != nil {
		return nil, huma.Error400BadRequest(err.Error())
	}
	stored, err := s.store.SetSyncCredential(accessURL, simplefin.BridgeHost(accessURL))
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	// One forced sync on initial connection so balances appear without
	// waiting for the 6-hour scheduler. Sync (not Trigger) bypasses only
	// the manual interval: it still honors the in-flight guard and the
	// post-429 blackout, and it leaves lastTrigger untouched so the manual
	// throttle is not overridden. Best-effort: a throttled or failed sync
	// never fails the connect itself. The calling user's runner runs it.
	if wasInitial && s.runner != nil {
		if err := s.runner.Sync(ctx); err != nil {
			log.Printf("simplefin initial sync failed: %v", err)
		} else {
			log.Printf("simplefin initial sync completed")
		}
	}
	return &syncCredentialOutput{Body: syncCredentialBody{Configured: true, BridgeHost: stored.BridgeHost, UpdatedAt: stored.UpdatedAt}}, nil
}

func (s *handler) disconnectSyncCredential(ctx context.Context, _ *struct{}) (*syncCredentialOutput, error) {
	if err := s.store.ClearSyncCredential(); err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	return &syncCredentialOutput{Body: syncCredentialBody{Configured: false}}, nil
}
