package api

import (
	"context"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

type statusOutput struct {
	Body struct {
		ReadOnly bool `json:"readOnly"`
		// HasModel reports whether this user has canonical rows. It is a cheap
		// presence check, not a model read.
		HasModel       bool `json:"hasModel"`
		SyncConfigured bool `json:"syncConfigured"`
		// LastSyncAt is the last successful sync completion time (RFC3339
		// UTC), omitted when no sync has completed yet.
		LastSyncAt string `json:"lastSyncAt,omitempty"`
		// NextSyncAt is a due-by bound after LastSyncAt (one scheduler
		// interval plus maximum jitter), not the exact next scheduled
		// fire time: the scheduler usually fires sooner, while a DST
		// fall-back day or a slow run can push a healthy run past this
		// bound, at worst causing an early stale warning. Omitted when
		// no sync has completed yet or the recorded time does not parse.
		NextSyncAt string `json:"nextSyncAt,omitempty"`
		// SyncQuotaUsed counts Bridge hits in the trailing 24 hours.
		// SyncQuotaLimit is the Bridge daily allowance.
		SyncQuotaUsed  int `json:"syncQuotaUsed"`
		SyncQuotaLimit int `json:"syncQuotaLimit"`
		// SyncError is the last non-fatal or failed sync condition.
		SyncError *store.SyncError `json:"syncError,omitempty"`
	}
}

type statusStore interface {
	ModelExists() (bool, error)
	GetLastSyncTime() (string, error)
	GetSyncError() (*store.SyncError, error)
}

func registerStatus(api huma.API, st statusStore, config Config) {
	huma.Register(api, huma.Operation{
		OperationID: "get-server-status",
		Method:      "GET",
		Path:        "/v1/status",
		Summary:     "Report server write availability and auth state",
	}, func(ctx context.Context, _ *struct{}) (*statusOutput, error) {
		output := &statusOutput{}
		// ReadOnly reports whether this caller may write at all: the
		// server kill switch, or the per-user write permission the
		// write middleware enforces from the shared effect
		// classification (see read_only.go).
		output.Body.ReadOnly = config.ReadOnly
		if config.CanWrite != nil && !config.CanWrite(ctx) {
			output.Body.ReadOnly = true
		}
		hasModel, err := st.ModelExists()
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		output.Body.HasModel = hasModel
		output.Body.SyncConfigured = config.SyncRunner.IsConfigured()
		lastSync, err := st.GetLastSyncTime()
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		output.Body.LastSyncAt = lastSync
		if parsed, err := time.Parse(time.RFC3339, lastSync); err == nil {
			output.Body.NextSyncAt = simplefin.SyncDueBy(parsed).UTC().Format(time.RFC3339)
		}
		syncError, err := st.GetSyncError()
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		output.Body.SyncError = syncError
		if config.SyncRunner != nil {
			used, limit := config.SyncRunner.QuotaUsage()
			output.Body.SyncQuotaUsed = used
			output.Body.SyncQuotaLimit = limit
		}
		return output, nil
	})
}
