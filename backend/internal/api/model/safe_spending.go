package model

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type safeSpendingOutput struct {
	Body struct {
		Settings *types.SafeSpendingSettings `json:"settings"`
	}
}

type safeSpendingInput struct {
	Body safeSpendingBody
}

type safeSpendingBody types.SafeSpendingSettings

func (b *safeSpendingBody) UnmarshalJSON(data []byte) error {
	// Huma applies defaults to omitted fields but skips validation for null
	// optional fields. A supplied setting must still be a number.
	type plain safeSpendingBody
	var decoded struct {
		*plain
		CycleStartDay optional[int]     `json:"cycleStartDay"`
		CardPayoffDay optional[int]     `json:"cardPayoffDay"`
		SavingsTarget optional[float64] `json:"savingsTarget"`
	}
	decoded.plain = (*plain)(b)
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if decoded.CycleStartDay.Null || decoded.CardPayoffDay.Null || decoded.SavingsTarget.Null {
		return fmt.Errorf("cycleStartDay, cardPayoffDay, and savingsTarget cannot be null")
	}
	b.CycleStartDay = decoded.CycleStartDay.Value
	b.CardPayoffDay = decoded.CardPayoffDay.Value
	b.SavingsTarget = decoded.SavingsTarget.Value
	return nil
}

func (s *handler) getSafeSpendingSettings(_ context.Context, _ *struct{}) (*safeSpendingOutput, error) {
	settings, err := s.store.GetSafeSpendingSettings()
	if err != nil {
		return nil, huma.Error500InternalServerError("Cannot load safe card spending settings")
	}
	output := &safeSpendingOutput{}
	output.Body.Settings = settings
	return output, nil
}

func (s *handler) setSafeSpendingSettings(_ context.Context, input *safeSpendingInput) (*safeSpendingOutput, error) {
	settings := types.SafeSpendingSettings(input.Body)
	// A null selection keeps the existing automatic cash-account fallback;
	// an explicit empty list selects no cash account. An explicit selection
	// must name cash accounts that actually have balance evidence; otherwise
	// the summary cannot show a cash figure.
	if len(settings.CashAccountIDs) > 0 {
		model, err := s.store.LoadModel()
		if err != nil {
			return nil, huma.Error500InternalServerError("Cannot load the financial model")
		}
		observed := map[string]bool{}
		cut := time.Now().Unix()
		if model == nil {
			return nil, huma.Error422UnprocessableEntity("No account has a recorded balance yet. Save account balances before selecting Safe Spending cash accounts.")
		}
		for _, checkpoint := range model.Checkpoints {
			if checkpoint.ObservedAt <= cut {
				observed[checkpoint.AccountID] = true
			}
		}
		for _, id := range settings.CashAccountIDs {
			if !observed[id] {
				return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("Spending account %s has no recorded balance, so Safe Spending cannot show cash. Select an account with a balance check.", id))
			}
		}
	}
	if err := s.store.SetSafeSpendingSettings(settings); err != nil {
		return nil, huma.Error500InternalServerError("Cannot save safe card spending settings")
	}
	output := &safeSpendingOutput{}
	output.Body.Settings = &settings
	return output, nil
}
