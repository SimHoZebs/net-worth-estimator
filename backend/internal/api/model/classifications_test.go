package model

import (
	"context"
	"errors"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

func statusOf(err error) int {
	if withStatus, ok := err.(interface{ GetStatus() int }); ok {
		return withStatus.GetStatus()
	}
	return 0
}

func TestClassificationErrorStatuses(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{name: "not found", err: store.NotFound("missing"), want: 404},
		{name: "conflict", err: store.ErrAccountClassificationConflict, want: 409},
		{name: "invalid candidate", err: store.ErrAccountClassificationInvalid, want: 422},
		{name: "other", err: errors.New("boom"), want: 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusOf(classificationError(context.Background(), tc.err)); got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}
}
