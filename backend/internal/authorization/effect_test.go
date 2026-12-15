package authorization

import (
	"net/http"
	"testing"
)

func TestEffectForRequestSharingPolicyPreviewShape(t *testing.T) {
	cases := []struct {
		path string
		want Effect
	}{
		{"/v1/shared/policies/group-1/preview", EffectCompute},
		{"/v1/shared/policies/group-1/nested/preview", EffectWrite},
		{"/v1/shared/policies//preview", EffectWrite},
		{"/v1/shared/policies/preview", EffectWrite},
		{"/v1/shared/policies/group-1", EffectWrite},
	}
	for _, tc := range cases {
		if got := EffectForRequest(http.MethodPost, tc.path); got != tc.want {
			t.Errorf("POST %s: effect %v, want %v", tc.path, got, tc.want)
		}
	}
}
