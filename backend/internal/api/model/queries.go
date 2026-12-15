package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/businesslogos"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Purpose-built reads for row-first clients. Each endpoint answers one
// question a screen actually asks instead of dumping a table. Every
// response carries the stored model revision, so callers that combine
// queries can compare revisions and refetch on skew instead of rendering
// a torn view.

// isSyncOwned mirrors the frontend rule: row authorship is "user"
// (owner-authored) or
// a sync-owned name set by the server. Any other non-empty author is
// system-owned sync output, matched by exclusion rather than by name.
func isSyncOwned(source string) bool {
	return source != "" && source != "user"
}

func transactionTouchesAccount(transaction types.Transaction, accountID string) bool {
	if transaction.SourceAccountID != nil && *transaction.SourceAccountID == accountID {
		return true
	}
	for _, destination := range transaction.Destinations {
		if destination == accountID {
			return true
		}
	}
	return false
}

// isArchivedDebt hides a paid-off configured liability: an account with
// payment terms whose latest observed balance at or before the viewed
// date is effectively zero. The observed balance comes from the history application's
// selected observation, so same-day instant ordering agrees with the
// current position. Terms, not account kind, select the set.
func isArchivedDebt(terms map[string]types.PaymentTerms, account types.Account, observedBalance *float64) bool {
	if _, ok := terms[account.ID]; !ok || observedBalance == nil {
		return false
	}
	return *observedBalance > -0.005 && *observedBalance < 0.005
}

type accountBalanceRow struct {
	ComponentBalance *float64              `json:"componentBalance,omitempty" doc:"Unrounded modeled balance for a component of one visible account"`
	Display          *types.AccountDisplay `json:"display,omitempty"`
	// LoanTerms are the visible loan's editor terms computed from its
	// stored rules; absent for non-loan accounts and unrepresentable rules.
	LoanTerms     *types.ServedLoanTerms `json:"loanTerms,omitempty" doc:"Loan editor terms computed from the stored loan rules"`
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Kind          types.AccountKind      `json:"kind" enum:"cash,investment,debt,credit_card,property"`
	Enabled       bool                   `json:"enabled"`
	Archived      bool                   `json:"archived"`
	Color         *string                `json:"color,omitempty"`
	MinBalance    *float64               `json:"minBalance"`
	MaxBalance    *float64               `json:"maxBalance"`
	Balance       float64                `json:"balance"`
	ObservedOn    types.IsoDate          `json:"observedOn"`
	HasCheckpoint bool                   `json:"hasCheckpoint"`
	SyncOwned     bool                   `json:"syncOwned"`
	ReadOnly      bool                   `json:"readOnly"`
	// Institution is the bank organization name for the linked bridge
	// account, empty for manual accounts or when the bridge reported
	// none. It identifies where a synced account came from.
	Institution *string `json:"institution,omitempty"`
	// SyncedName is the bridge account name snapshot from the sync
	// link; it can differ from the owner's account name after a rename.
	SyncedName *string `json:"syncedName,omitempty"`
	// Currency is the bridge account currency from the sync link.
	Currency *string `json:"currency,omitempty"`
	// ObservedBalance is the latest observation at or before AsOf,
	// separate from the current Balance after later recorded actuals.
	// Nil when unobserved.
	ObservedBalance *float64 `json:"observedBalance,omitempty"`
	// ObservedAt is the required observation instant (Unix).
	ObservedAt *int64 `json:"observedAt,omitempty"`
	// AvailableBalance is the latest observation's bank-reported available
	// cash or credit. Nil when the bank reported none.
	AvailableBalance *float64 `json:"availableBalance,omitempty"`
	// DisplayBasis selects the owner-facing current balance: available
	// (the default) or posted. It never changes the modeled balance.
	DisplayBasis types.DisplayBasis `json:"displayBasis,omitempty" enum:"available,posted"`
	// StatementClosingDay is the account's authoritative closing day,
	// 1..31; null when unknown. Only credit cards can carry a value.
	StatementClosingDay *int `json:"statementClosingDay"`
	// StatementClosingDaySource is the provenance of the closing day:
	// owner when the owner set or cleared it, detected when closing-day
	// detection filled an unknown day, null when never set. Read-only;
	// the server sets it on every account write.
	StatementClosingDaySource *string `json:"statementClosingDaySource"`
	// KindSource is the provenance of Kind: owner when the owner chose the
	// kind, system when sync provisioning classified the account, null for
	// rows that predate kind provenance. Read-only; the server sets it on
	// every account write.
	KindSource *string `json:"kindSource"`
	// RecognizedBusinessKey is a curated catalog key computed from the sync
	// link and the owner's account name. It is read-only response metadata:
	// it is not stored on the account, never affects its kind, and is absent
	// when no business is recognized unambiguously.
	RecognizedBusinessKey *string `json:"recognizedBusinessKey,omitempty" doc:"Curated business-logo key recognized from bridge identity or the account name"`
}

type accountBalancesOutput struct {
	Body struct {
		Accounts []accountBalanceRow `json:"accounts"`
		AsOf     types.IsoDate       `json:"asOf"`
		Revision string              `json:"revision"`
	} `json:"body"`
}

// listAccountBalances answers "what does each account hold as of this date".
// Balance is the latest applicable checkpoint plus later recorded actuals at
// the end of AsOf. The latest observed total and its timestamp travel
// separately; unclaimed schedule occurrences do not change current balance.
func (s *handler) listAccountBalances(ctx context.Context, input *struct {
	AsOf string `query:"asOf" doc:"Cut YYYY-MM-DD (end of day, inclusive) or RFC 3339 instant; defaults to today's UTC date"`
}) (*accountBalancesOutput, error) {
	// The revision and the model come from one read transaction. Account
	// links, recognizedBusinessKey, and catalog asset hashes are computed
	// fresh from each response and stay outside that revision, so a
	// link-only update changes the logo without a model write.
	model, revision, err := s.store.LoadModelWithRevision()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	rawCut := input.AsOf
	if rawCut == "" {
		rawCut = time.Now().UTC().Format("2006-01-02")
	}
	// Normalize calendar fields to the parsed cut day: an RFC 3339 cut
	// must not echo as a date-only value. The exact instant stays in the
	// timestamp fields (ObservedAt) where needed. A malformed cut is
	// client input, not a server failure.
	_, cutDayStr, err := domain.ParseAsOfCut(rawCut)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	cutDay := types.IsoDate(cutDayStr)
	position, err := domain.ResolveCurrentPosition(model, rawCut, types.ModelOverrides{})
	if err != nil {
		var preparationError *domain.SimulationPreparationError
		if errors.As(err, &preparationError) {
			return nil, huma.Error422UnprocessableEntity(preparationError.Error())
		}
		return nil, apierror.Internal(ctx, err)
	}
	byAccount := make(map[string]types.PositionAccount, len(position.Accounts))
	for _, account := range position.Accounts {
		byAccount[account.AccountID] = account
	}
	// Bridge identity travels on the sync link, keyed by model account.
	// One model account links to at most one bridge account.
	links, linksErr := s.store.ListAccountLinks()
	if linksErr != nil {
		return nil, apierror.Internal(ctx, linksErr)
	}
	byModelAccount := make(map[string]store.AccountLink, len(links))
	for _, link := range links {
		byModelAccount[link.ModelAccountID] = link
	}
	rows := []accountBalanceRow{}
	if model != nil {
		terms := domain.PaymentTermsByAccount(model)
		scheduleByID := make(map[string]types.Schedule, len(model.Schedules))
		for _, schedule := range model.Schedules {
			scheduleByID[schedule.ID] = schedule
		}
		components := map[string]bool{}
		for _, a := range model.Accounts {
			if a.Display != nil {
				for _, c := range a.Display.Components {
					components[c.AccountID] = true
				}
			}
		}
		for _, account := range model.Accounts {
			adjusted := byAccount[account.ID]
			observedOn := cutDay
			hasCheckpoint := adjusted.ObservedBalance != nil
			if hasCheckpoint {
				observedOn = latestObservationDay(adjusted, cutDay)
			}
			_, syncOwned := byModelAccount[account.ID]
			if model != nil {
				for _, checkpoint := range model.Checkpoints {
					if checkpoint.AccountID == account.ID && isSyncOwned(checkpoint.Source) {
						syncOwned = true
						break
					}
				}
			}
			if model != nil && !syncOwned {
				for _, transaction := range model.Transactions {
					if isSyncOwned(transaction.Source) && transactionTouchesAccount(transaction, account.ID) {
						syncOwned = true
						break
					}
				}
			}
			var institution, syncedName, currency *string
			if link, ok := byModelAccount[account.ID]; ok {
				if strings.TrimSpace(link.Institution) != "" {
					institution = &link.Institution
				}
				if strings.TrimSpace(link.BridgeName) != "" {
					syncedName = &link.BridgeName
				}
				if strings.TrimSpace(link.Currency) != "" {
					currency = &link.Currency
				}
			}
			row := accountBalanceRow{
				Display:                   account.Display,
				ID:                        account.ID,
				Name:                      account.Name,
				Kind:                      account.Kind,
				Enabled:                   account.Enabled,
				Archived:                  isArchivedDebt(terms, account, adjusted.ObservedBalance),
				Color:                     account.Color,
				MinBalance:                account.MinBalance,
				MaxBalance:                account.MaxBalance,
				Balance:                   adjusted.Balance,
				ObservedOn:                observedOn,
				HasCheckpoint:             hasCheckpoint,
				SyncOwned:                 syncOwned,
				ReadOnly:                  s.readOnly || syncOwned,
				Institution:               institution,
				SyncedName:                syncedName,
				Currency:                  currency,
				ObservedBalance:           adjusted.ObservedBalance,
				ObservedAt:                adjusted.ObservedAt,
				AvailableBalance:          adjusted.AvailableBalance,
				DisplayBasis:              account.DisplayBasis,
				StatementClosingDay:       account.StatementClosingDay,
				StatementClosingDaySource: account.StatementClosingDaySource,
				KindSource:                account.KindSource,
			}
			bridgeInstitution, bridgeName := "", ""
			if institution != nil {
				bridgeInstitution = *institution
			}
			if syncedName != nil {
				bridgeName = *syncedName
			}
			if key := businesslogos.Recognize(bridgeInstitution, bridgeName, account.Name); key != "" {
				row.RecognizedBusinessKey = &key
			}
			if components[account.ID] {
				value := adjusted.UnroundedBalance
				row.ComponentBalance = &value
			}
			if account.Display != nil && !types.IsPassthroughDisplay(account.Display, account.ID) {
				charge, chargeOK := scheduleByID[account.Display.InterestScheduleID]
				payment, paymentOK := scheduleByID[account.Display.PaymentScheduleID]
				if chargeOK && paymentOK {
					row.LoanTerms = domain.ServedLoanTermsFor(account.ID, charge, payment)
				}
			}
			rows = append(rows, row)
		}
	}
	output := &accountBalancesOutput{}
	output.Body.Accounts = rows
	output.Body.AsOf = cutDay
	output.Body.Revision = revision
	return output, nil
}

// latestObservationDay returns the UTC day of the latest observation at
// or before asOf, derived from the history application's selected observation so the
// account list agrees with the current position at the same cut.
func latestObservationDay(adjusted types.PositionAccount, asOf types.IsoDate) types.IsoDate {
	if adjusted.ObservedAt == nil {
		return asOf
	}
	return types.IsoDate(time.Unix(*adjusted.ObservedAt, 0).UTC().Format("2006-01-02"))
}

type transactionRow struct {
	ID              string                            `json:"id"`
	Name            string                            `json:"name"`
	SourceAccountID *string                           `json:"sourceAccountId"`
	Destinations    []string                          `json:"destinations" nullable:"true"`
	Amount          types.TransactionAmountResolution `json:"amount"`
	StartDate       types.IsoDate                     `json:"startDate"`
	EndDate         *types.IsoDate                    `json:"endDate"`
	Priority        *int                              `json:"priority,omitempty"`
	Enabled         bool                              `json:"enabled"`
	SyncOwned       bool                              `json:"syncOwned"`
	Claim           *types.TransactionClaim           `json:"claim,omitempty"`
	Pending         bool                              `json:"pending,omitempty"`
	Void            bool                              `json:"void,omitempty"`
	PostedTime      int64                             `json:"postedTime,omitempty"`
	TransactionTime int64                             `json:"transactionTime,omitempty"`
	Category        string                            `json:"category,omitempty" enum:"INCOME,TRANSFER_IN,TRANSFER_OUT,LOAN_PAYMENTS,BANK_FEES,ENTERTAINMENT,FOOD_AND_DRINK,GENERAL_MERCHANDISE,HOME_IMPROVEMENT,MEDICAL,PERSONAL_CARE,GENERAL_SERVICES,GOVERNMENT_AND_NON_PROFIT,TRANSPORTATION,TRAVEL,RENT_AND_UTILITIES,TRANSFER_IN_ACCOUNT_TRANSFER,TRANSFER_IN_FROM_PEOPLE,TRANSFER_OUT_ACCOUNT_TRANSFER,TRANSFER_OUT_PAYMENTS_TO_PEOPLE,BANK_FEES_INTEREST_CHARGED,BANK_FEES_CHARGES,ENTERTAINMENT_STREAMING,ENTERTAINMENT_MOVIES_AND_EVENTS,ENTERTAINMENT_GAMES_AND_HOBBIES,FOOD_AND_DRINK_GROCERIES,FOOD_AND_DRINK_DINING_OUT,FOOD_AND_DRINK_COFFEE,FOOD_AND_DRINK_DELIVERY,GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES,GENERAL_MERCHANDISE_ELECTRONICS,GENERAL_MERCHANDISE_GIFTS,GENERAL_MERCHANDISE_GENERAL_SHOPPING,MEDICAL_PHARMACY,MEDICAL_CARE,PERSONAL_CARE_GYMS_AND_FITNESS,PERSONAL_CARE_HAIR_AND_BEAUTY,GENERAL_SERVICES_INSURANCE,GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS,GENERAL_SERVICES_PETS,GENERAL_SERVICES_OTHER_SERVICES,GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES,GOVERNMENT_AND_NON_PROFIT_DONATIONS,TRANSPORTATION_PUBLIC_TRANSIT,TRANSPORTATION_GAS,TRANSPORTATION_PARKING_AND_TOLLS,TRANSPORTATION_TAXIS_AND_RIDE_SHARES,TRANSPORTATION_BIKES_AND_SCOOTERS,TRANSPORTATION_CAR_UPKEEP,RENT_AND_UTILITIES_HOUSING_BILLS,RENT_AND_UTILITIES_PHONE"`
	CategorySource  string                            `json:"categorySource,omitempty"`
	// RecognizedBusinessKey is read-only response metadata matched from
	// retained bank merchant/payee evidence, then the transaction name. It is
	// absent for internal two-sided transfers and ambiguous or unsupported
	// matches, and never changes the canonical model or its revision.
	RecognizedBusinessKey *string `json:"recognizedBusinessKey,omitempty" doc:"Curated merchant-logo key recognized from bank evidence or the transaction name"`
	// ReceiptIDs is the reverse lookup this row displays, read once for the
	// whole list instead of loading the model document.
	ReceiptIDs []string `json:"receiptIds,omitempty"`
	// FixedAmount is the stored descriptor's fixed figure through the
	// shared fixed-amount rule; null when the amount is calculated.
	FixedAmount *float64 `json:"fixedAmount,omitempty" doc:"Fixed amount through the shared fixed-amount rule; absent when calculated"`
	// AnnualIncreasePercent is the yearly percent from the stored growth
	// binding, or zero when the descriptor carries none.
	AnnualIncreasePercent float64 `json:"annualIncreasePercent" doc:"Annual increase percent from the stored growth binding; zero when none"`
}

// transactionDay renders a unix stamp as a UTC calendar day for display rows.
func transactionDay(stamp int64) types.IsoDate {
	return types.IsoDate(time.Unix(stamp, 0).UTC().Format("2006-01-02"))
}

type transactionListOutput struct {
	Body struct {
		Transactions []transactionRow `json:"transactions"`
		Revision     string           `json:"revision"`
	} `json:"body"`
}

// listTransactions answers "which transactions touch this account" (or all of
// them). Schedules are not transactions: they answer a different
// question and travel through listSchedules. Amount display resolution
// still comes from projection transaction events, which already travel with
// projection results.
func (s *handler) listTransactions(ctx context.Context, input *struct {
	AccountID string `query:"accountId" doc:"Only transactions touching this account"`
}) (*transactionListOutput, error) {
	all, revision, err := s.store.ListTransactions(input.AccountID)
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	transactions := []transactionRow{}
	if len(all) > 0 {
		transactionIDs := make([]string, 0, len(all))
		for _, transaction := range all {
			transactionIDs = append(transactionIDs, transaction.ID)
			syncOwned := isSyncOwned(transaction.Source)
			startDate := transactionDay(transaction.TransactionTime)
			if startDate == "" {
				startDate = transactionDay(transaction.PostedTime)
			}
			fixedAmount, isFixed := domain.FixedAmount(transaction.Amount)
			row := transactionRow{
				AnnualIncreasePercent: domain.AnnualIncreasePercent(transaction.Amount),
				ID:                    transaction.ID,
				Name:                  transaction.Name,
				SourceAccountID:       transaction.SourceAccountID,
				Destinations:          transaction.Destinations,
				Amount:                transaction.Amount,
				StartDate:             startDate,
				Enabled:               transaction.Enabled,
				SyncOwned:             syncOwned,
				// Bank rows are owner-editable including pending and void,
				// so the row carries no readOnly field at all.
				Claim:           transaction.Claim,
				Pending:         transaction.Pending,
				Void:            transaction.Void,
				PostedTime:      transaction.PostedTime,
				TransactionTime: transaction.TransactionTime,
			}
			if isFixed {
				row.FixedAmount = &fixedAmount
			}
			transactions = append(transactions, row)
		}
		categories, err := s.store.LoadTransactionCategories(transactionIDs)
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		for index := range transactions {
			if item, ok := categories[transactions[index].ID]; ok {
				transactions[index].Category = item.Category
				transactions[index].CategorySource = item.Source
			}
		}
		if s.receipts != nil {
			links, err := s.receipts.ListLinks()
			if err != nil {
				return nil, apierror.Internal(ctx, err)
			}
			for index := range transactions {
				transactions[index].ReceiptIDs = links[transactions[index].ID]
			}
		}
		// Read retained evidence only for rows eligible after the account
		// filter and two-sided-transfer exclusion. The store batches these IDs
		// and scopes them to this user. The facts JSON includes the source-reported
		// amount, but recognition uses only merchant and payee fields, exposes no
		// facts, and does not reselect financial amount data or sync keys.
		recognitionIDs := make([]string, 0, len(transactions))
		recognitionRows := make([]int, 0, len(transactions))
		for index, row := range transactions {
			if row.SourceAccountID == nil || len(row.Destinations) == 0 {
				recognitionIDs = append(recognitionIDs, row.ID)
				recognitionRows = append(recognitionRows, index)
			}
		}
		factsByTransaction, err := s.store.LoadTransactionSourceFacts(recognitionIDs)
		if err != nil {
			return nil, apierror.Internal(ctx, err)
		}
		// Rows with both an account source and account destinations stay on
		// the generic two-sided transfer arrow and are absent from this loop.
		for _, index := range recognitionRows {
			row := &transactions[index]
			merchantName, payee := "", ""
			if facts, ok := factsByTransaction[row.ID]; ok {
				merchantName = facts.Metadata["merchant_name"]
				payee = facts.Payee
			}
			if key := businesslogos.RecognizeTransaction(merchantName, payee, row.Name); key != "" {
				row.RecognizedBusinessKey = &key
			}
		}
	}
	output := &transactionListOutput{}
	output.Body.Transactions = transactions
	output.Body.Revision = revision
	return output, nil
}

// scheduleRow is one schedule as served to row-first clients: the stored
// schedule plus its fixed figure and annual increase percent through the
// shared amount rules, so clients never re-parse the stored descriptor.
type scheduleRow struct {
	ID                    string                            `json:"id"`
	Name                  string                            `json:"name"`
	SourceAccountID       *string                           `json:"sourceAccountId"`
	Destinations          []string                          `json:"destinations" nullable:"true"`
	Amount                types.TransactionAmountResolution `json:"amount"`
	Recurrence            types.Recurrence                  `json:"recurrence"`
	StartDate             types.IsoDate                     `json:"startDate"`
	EndDate               *types.IsoDate                    `json:"endDate"`
	AnnualCap             *float64                          `json:"annualCap"`
	Priority              int                               `json:"priority"`
	Enabled               bool                              `json:"enabled"`
	FixedAmount           *float64                          `json:"fixedAmount,omitempty" doc:"Fixed amount through the shared fixed-amount rule; absent when calculated"`
	AnnualIncreasePercent float64                           `json:"annualIncreasePercent" doc:"Annual increase percent from the stored growth binding; zero when none"`
}

func scheduleRowOf(schedule types.Schedule) scheduleRow {
	row := scheduleRow{
		ID:                    schedule.ID,
		Name:                  schedule.Name,
		SourceAccountID:       schedule.SourceAccountID,
		Destinations:          schedule.Destinations,
		Amount:                schedule.Amount,
		Recurrence:            schedule.Recurrence,
		StartDate:             schedule.StartDate,
		EndDate:               schedule.EndDate,
		AnnualCap:             schedule.AnnualCap,
		Priority:              schedule.Priority,
		Enabled:               schedule.Enabled,
		AnnualIncreasePercent: domain.AnnualIncreasePercent(schedule.Amount),
	}
	if value, fixed := domain.FixedAmount(schedule.Amount); fixed {
		row.FixedAmount = &value
	}
	return row
}

type scheduleListOutput struct {
	Body struct {
		Schedules []scheduleRow `json:"schedules"`
		Revision  string        `json:"revision"`
	} `json:"body"`
}

// listSchedules answers "which standing schedules touch this account"
// (or all of them). A schedule owns repetition; it is not a transaction and never
// appears in the transactions list. Rows keep the model's storage order, which is
// the owner's execution priority order.
func (s *handler) listSchedules(ctx context.Context, input *struct {
	AccountID string `query:"accountId" doc:"Only schedules touching this account"`
}) (*scheduleListOutput, error) {
	schedules, revision, err := s.store.ListSchedules(input.AccountID)
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	rows := []scheduleRow{}
	for _, schedule := range schedules {
		rows = append(rows, scheduleRowOf(schedule))
	}
	output := &scheduleListOutput{}
	output.Body.Schedules = rows
	output.Body.Revision = revision
	return output, nil
}

type transactionCatalogOutput struct {
	Body struct {
		Items []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"items"`
		Revision string `json:"revision"`
	} `json:"body"`
}

// listTransactionCatalog answers "which transactions can this picker reference".
// Amount editors, funding-source pickers, and evaluation forms need id and
// name only; the full descriptors stay with the transactions query.
func (s *handler) listTransactionCatalog(ctx context.Context, _ *struct{}) (*transactionCatalogOutput, error) {
	catalog, revision, err := s.store.ListTransactionCatalog()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	output := &transactionCatalogOutput{}
	output.Body.Items = []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"name"`
	}{}
	for _, item := range catalog {
		output.Body.Items = append(output.Body.Items, struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
			Name string `json:"name"`
		}{ID: item.ID, Kind: item.Kind, Name: item.Name})
	}
	output.Body.Revision = revision
	return output, nil
}

type evaluationSummaryOutput struct {
	Body struct {
		Evaluations types.EvaluationTables `json:"evaluations"`
		Revision    string                 `json:"revision"`
	} `json:"body"`
}

// listEvaluationSummary answers "which evaluations exist and what are they
// called". Pins, grids, and the independence configure screen read instance
// identity and configs here. The tables hold a handful of rows, so the full
// configs travel with the summary instead of a second fetch per row.
func (s *handler) listEvaluationSummary(ctx context.Context, _ *struct{}) (*evaluationSummaryOutput, error) {
	evaluations, revision, err := s.store.ListEvaluations()
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	output := &evaluationSummaryOutput{}
	output.Body.Evaluations = evaluations
	output.Body.Revision = revision
	return output, nil
}

type checkpointListOutput struct {
	Body struct {
		Checkpoints []types.Checkpoint `json:"checkpoints"`
		Revision    string             `json:"revision"`
	} `json:"body"`
}

// listCheckpoints answers "what observations exist for this account and
// window". The outlook cash-flow ledger pages through these instead of the
// whole checkpoint table.
func (s *handler) listCheckpoints(ctx context.Context, input *struct {
	AccountID string `query:"accountId" doc:"Only checkpoints for this account"`
	Since     string `query:"since" doc:"First date YYYY-MM-DD inclusive (derived from instant)"`
	Until     string `query:"until" doc:"Last date YYYY-MM-DD inclusive (derived from instant)"`
}) (*checkpointListOutput, error) {
	checkpoints, revision, err := s.store.ListCheckpoints(input.AccountID, input.Since, input.Until)
	if err != nil {
		return nil, apierror.Internal(ctx, err)
	}
	if checkpoints == nil {
		checkpoints = []types.Checkpoint{}
	}
	output := &checkpointListOutput{}
	output.Body.Checkpoints = checkpoints
	output.Body.Revision = revision
	return output, nil
}
