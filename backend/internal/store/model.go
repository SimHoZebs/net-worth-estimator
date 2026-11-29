package store

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// ModelReader reads the canonical financial model for one user scope.
type ModelReader interface {
	LoadModel() (*types.FinancialModel, error)
}

// ModelStore owns canonical model presence and whole-model initialization or
// import. Row-level finance writes live in FinanceStore.
type ModelStore interface {
	ModelReader
	ModelExists() (bool, error)
	InitializeModel() error
	ImportModel(doc *types.FinancialModel) (*types.FinancialModel, error)
}
