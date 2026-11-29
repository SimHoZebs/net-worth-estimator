package store

// GmailStore owns per-user Gmail OAuth state and scan progress. Secrets stay in
// the credential row and never enter API payloads or logs.
type GmailStore interface {
	// GetGmailCredential reports the stored Gmail OAuth state, or a
	// disconnected credential with DefaultGmailLookbackDays when no
	// connection has been stored. Secrets stay in the row.
	GetGmailCredential() (GmailCredential, error)
	// ConnectGmail stores a Gmail OAuth grant: refresh and access
	// tokens, the consented account, and the granted scopes. It stamps
	// the connection time and clears any pending authorization state.
	ConnectGmail(grant GmailCredential) (GmailCredential, error)
	// UpdateGmailToken replaces the stored access token after a
	// server-side refresh. A non-empty refresh token rotates the stored
	// grant; an empty one keeps the existing refresh token.
	UpdateGmailToken(accessToken string, accessExpiryUnix int64, refreshToken string) (GmailCredential, error)
	// SetGmailLookback stores the configurable initial scan lookback in
	// days. Callers validate the range; the store persists it.
	SetGmailLookback(days int) (GmailCredential, error)
	// SetGmailScanCursor records the incremental scan cursor after a
	// completed scan (INT-03). History ID and completion time persist
	// together so a scan never resumes from a half-written cursor.
	SetGmailScanCursor(historyID, scannedAt string) (GmailCredential, error)
	// SetGmailPendingState records the in-flight OAuth CSRF state.
	SetGmailPendingState(state string, pendingAtUnix int64) error
	// ClearGmailCredential disconnects Gmail: tokens, account display,
	// and scan cursor are forgotten. The lookback preference is kept so
	// a reconnect resumes with the user's window.
	ClearGmailCredential() error
}
