package model

import (
	"context"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type transactionCategoryBody struct {
	// Category is one supported category key. Null clears the owner override
	// and returns to the bank value or classifier result.
	Category *string `json:"category" nullable:"true" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES" doc:"Supported category key; null clears the override"`
}

type transactionCategoryOutput struct {
	Body struct {
		TransactionID  string `json:"transactionId"`
		Category       string `json:"category,omitempty" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES"`
		CategorySource string `json:"categorySource,omitempty"`
	} `json:"body"`
}

func (s *handler) setTransactionCategory(_ context.Context, input *struct {
	ID   string                  `path:"id"`
	Body transactionCategoryBody `json:"body"`
}) (*transactionCategoryOutput, error) {
	if input.Body.Category != nil {
		value := strings.TrimSpace(*input.Body.Category)
		if !types.ValidCategory(value) {
			return nil, huma.Error422UnprocessableEntity("unsupported category")
		}
		input.Body.Category = &value
	}
	result, err := s.store.SetUserTransactionCategory(input.ID, input.Body.Category)
	if err != nil {
		if store.IsNotFound(err) {
			return nil, huma.Error404NotFound("transaction not found")
		}
		return nil, huma.Error500InternalServerError(err.Error())
	}
	output := &transactionCategoryOutput{}
	output.Body.TransactionID = result.TransactionID
	output.Body.Category = result.Category
	output.Body.CategorySource = result.Source
	return output, nil
}
