package sqlite

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cities"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func (s *sqliteStore) GetFinancialProfile() (*types.FinancialProfile, error) {
	raw, found, err := readSettingsJSON(s.db, `SELECT profile_json FROM financial_profiles WHERE id = 1 AND user_id = ?`)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return decodeFinancialProfile(raw)
}

func decodeFinancialProfile(raw string) (*types.FinancialProfile, error) {
	var present map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &present); err != nil {
		return nil, err
	}
	for _, key := range []string{"city", "monthlySavingsGoal", "statedAnnualIncome", "onboardedAt"} {
		if _, ok := present[key]; !ok {
			return nil, fmt.Errorf("financial profile %s must be present", key)
		}
	}
	profile := &types.FinancialProfile{}
	if err := json.Unmarshal([]byte(raw), profile); err != nil {
		return nil, err
	}
	if err := validateFinancialProfile(*profile); err != nil {
		return nil, err
	}
	return profile, nil
}

func (s *sqliteStore) SetFinancialProfile(profile types.FinancialProfile) error {
	if err := validateFinancialProfile(profile); err != nil {
		return err
	}
	return writeSettingsJSON(s.db, `INSERT INTO financial_profiles (id, profile_json, user_id) VALUES (1, ?, ?)
		ON CONFLICT(user_id, id) DO UPDATE SET profile_json = excluded.profile_json`, profile)
}

// validateFinancialProfile applies the PUT rules to a stored document: the
// shared amount and stamp checks, plus a city that exists in the bundled
// dataset. Stored rows carry the canonical city fields; a geonameId the
// dataset no longer holds is corrupt, not a silent fallback.
func validateFinancialProfile(profile types.FinancialProfile) error {
	if err := types.ValidateFinancialProfile(profile); err != nil {
		return err
	}
	if profile.City != nil {
		if _, ok := cities.ByID(profile.City.GeonameID); !ok {
			return errors.New("city geonameId does not exist in the city dataset")
		}
	}
	return nil
}
