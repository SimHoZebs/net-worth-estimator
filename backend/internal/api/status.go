package api

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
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
			return nil, huma.Error500InternalServerError(err.Error())
		}
		output.Body.HasModel = hasModel
		output.Body.SyncConfigured = config.SyncRunner.IsConfigured()
		lastSync, err := st.GetLastSyncTime()
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		output.Body.LastSyncAt = lastSync
		syncError, err := st.GetSyncError()
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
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
