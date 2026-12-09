package api

import "net/http"

// socialProblem is the RFC 9457 problem body the social handlers have
// always emitted: exactly status, title, and detail. Huma's default
// ErrorModel rendering would add a $schema field (and Link header) the
// social clients never received, so social handlers return this type
// instead. The plan API keeps huma's default error rendering.
type socialProblem struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

func (p *socialProblem) Error() string  { return p.Detail }
func (p *socialProblem) GetStatus() int { return p.Status }
func (p *socialProblem) ContentType(ct string) string {
	if ct == "application/json" {
		return "application/problem+json"
	}
	return ct
}

// SocialProblem builds a problem error with the legacy social shape for
// the given status and detail. Title is the HTTP status text, matching
// the hand-rolled writers this replaces.
func SocialProblem(status int, detail string) error {
	return &socialProblem{Status: status, Title: http.StatusText(status), Detail: detail}
}
