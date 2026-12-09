// Package socialcontracts describes the wire DTOs of the device
// authorization routes (served by the identity service outside Huma)
// so the canonical OpenAPI catalog and generated client cover them.
// Group, sharing, and inbox DTOs live with their handlers, which now
// register those operations on Huma itself; device authorization stays
// a raw route because its handlers run in a different binary.
package socialcontracts

// Device authorization. Unlike the other social contracts these DTOs are
// owned by the identity service; they mirror its exported wire shape so the
// catalog can describe routes served by a different binary.

type DeviceStart struct {
	VerificationURI string `json:"verificationUri"`
	UserCode        string `json:"userCode"`
	DeviceCode      string `json:"deviceCode"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

type DevicePoll struct {
	DeviceCode string `json:"deviceCode"`
}

type DeviceRefresh struct {
	RefreshToken string `json:"refreshToken"`
}

type DeviceTokens struct {
	Status       string `json:"status" enum:"pending,complete"`
	Subject      string `json:"subject,omitempty"`
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	ExpiresIn    int    `json:"expiresIn,omitempty"`
}
