package sqlite

import (
	"database/sql"
	"encoding/json"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// ClosingDaySuggestion reports the detected closing day for one model account
// from its current active, non-dismissed, strong closing-day finding. It
// reports false when no single day qualifies: no finding, a moderate
// finding, a dismissed or rejected finding, a stale finding whose evidence
// changed, or rival findings for the same account.
func (s *sqliteStore) ClosingDaySuggestion(accountID string) (int, bool, error) {
	rows, err := s.db.Query(`SELECT f.detection_json FROM analysis_findings f
		JOIN analysis_runs r ON r.user_id = f.user_id AND r.id = f.run_id
		LEFT JOIN analysis_inputs i ON i.user_id = f.user_id
		WHERE f.analysis_type = ? AND f.status = 'active' AND f.dismissed = 0
		AND COALESCE(json_extract(f.review_json, '$.decision'), '') != 'rejected'
		AND NOT (r.input_revision != COALESCE(i.revision, 0))
		AND json_extract(f.detection_json, '$.accountId') = ? AND f.user_id = :user_id`, analysis.ClosingDayType, accountID)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	days := map[int]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, false, err
		}
		var detection types.AnalysisDetection
		if err := json.Unmarshal([]byte(raw), &detection); err != nil {
			return 0, false, err
		}
		if detection.Kind != analysis.ClosingDayType || detection.Strength != "strong" {
			continue
		}
		if detection.ClosingDay == nil || *detection.ClosingDay < 1 || *detection.ClosingDay > 31 {
			continue
		}
		days[*detection.ClosingDay] = true
	}
	if err := rows.Err(); err != nil {
		return 0, false, err
	}
	if len(days) != 1 {
		return 0, false, nil
	}
	for day := range days {
		return day, true, nil
	}
	return 0, false, nil
}

// fillDetectedClosingDays fills unknown card closing days from strong,
// active, non-dismissed, non-rejected closing-day findings. Every fill is a
// conditional compare-and-set in the publishing transaction: only a declared
// credit card with no day and no provenance takes the detected day, so
// owner writes and earlier fills always win. It reports whether any row
// changed so the publisher can dirty projections after commit.
func fillDetectedClosingDays(tx *userTx, findings []types.AnalysisDetection) (bool, error) {
	filled := false
	for _, item := range findings {
		if item.Kind != analysis.ClosingDayType || item.Strength != "strong" || item.AccountID == "" {
			continue
		}
		if item.ClosingDay == nil || *item.ClosingDay < 1 || *item.ClosingDay > 31 {
			continue
		}
		var dismissed int
		var review string
		if err := tx.QueryRow(`SELECT dismissed, COALESCE(review_json, '') FROM analysis_findings WHERE analysis_type = ? AND transaction_id = ? AND kind = ? AND user_id = :user_id`, analysis.ClosingDayType, item.TransactionID, item.Kind).Scan(&dismissed, &review); err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return false, err
		}
		if dismissed != 0 {
			continue
		}
		var decision struct {
			Decision string `json:"decision"`
		}
		if review != "" {
			if err := json.Unmarshal([]byte(review), &decision); err != nil {
				return false, err
			}
			if decision.Decision == "rejected" {
				continue
			}
		}
		result, err := tx.Exec(`UPDATE accounts SET statement_closing_day = ?, statement_closing_day_source = 'detected'
			WHERE id = ? AND user_id = :user_id AND kind = 'credit_card' AND statement_closing_day IS NULL AND statement_closing_day_source IS NULL`, *item.ClosingDay, item.AccountID)
		if err != nil {
			return false, err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return false, err
		}
		if changed > 0 {
			filled = true
		}
	}
	return filled, nil
}
