package simplefin

import (
	"math"
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// SettleCandidate is one settled bank row that could be the posted version
// of a hold, with evidence used to rank it.
type SettleCandidate struct {
	Transaction      types.Transaction
	Cents            int64
	DayGapDays       int
	AmountDeltaCents int64
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// Uses the same widened merchant key and merchant profile as the pending-to-posted convert.
func settleCandidate(voidRow types.Transaction, candidate types.Transaction) (SettleCandidate, bool) {
	profile := profileForTransaction(voidRow)
	staleCents, candidateCents, ok := settleJoinKeysWith(
		voidRow, candidate, profile.windowSeconds(), merchantNamesMatch,
	)
	if !ok {
		return SettleCandidate{}, false
	}
	if !profile.allowsAmount(staleCents, candidateCents) {
		return SettleCandidate{}, false
	}
	gap := reconciliationInstant(candidate) - reconciliationInstant(voidRow)
	return SettleCandidate{
		Transaction:      candidate,
		Cents:            candidateCents,
		DayGapDays:       int(math.Round(math.Abs(float64(gap)) / 86400)),
		AmountDeltaCents: candidateCents - staleCents,
	}, true
}

// SettleHoldClass is the one settlement-eligibility classification every
// layer reads. ServableHold rows receive ranked candidates; a live
// pending hold in an auto-converting profile is still a hold (the matcher
// answers an empty list and the picker stays hidden) but never serves
// candidates; anything else is not a hold at all.
type SettleHoldClass int

const (
	SettleHoldNotHold SettleHoldClass = iota
	SettleHoldServable
	SettleHoldAutoConverting
)

// ClassifySettleHold decides settlement eligibility in one place: a
// vanished hold always qualifies, a live pending hold qualifies only when
// its merchant profile never auto-converts, and non-bank or settled rows
// are not holds.
func ClassifySettleHold(transaction types.Transaction) SettleHoldClass {
	if transaction.Source != store.SourceBankSync {
		return SettleHoldNotHold
	}
	if transaction.Void && !transaction.Pending {
		return SettleHoldServable
	}
	if transaction.Pending && !transaction.Void {
		if profileForTransaction(transaction).AutoConvert {
			return SettleHoldAutoConverting
		}
		return SettleHoldServable
	}
	return SettleHoldNotHold
}

// SettleHoldEligible reports whether the row can receive settlement
// candidates: a vanished hold, or a live pending hold in a profile that
// never auto-converts; auto-converting holds need no picker.
func SettleHoldEligible(transaction types.Transaction) bool {
	return ClassifySettleHold(transaction) == SettleHoldServable
}

// SettleCandidates returns settled bank rows that could be the posted
// version of a vanished or live manual hold, ordered by date closeness
// then amount closeness; the caller decides whether the pair is unique.
func SettleCandidates(hold store.BankRow, bank []store.BankRow) []SettleCandidate {
	voidRow := hold.Transaction
	if ClassifySettleHold(voidRow) != SettleHoldServable || !hasSimpleFINKey(hold) {
		return nil
	}
	if cents, ok := transactionAmountCents(voidRow); !ok || cents <= 0 {
		return nil
	}
	candidates := make([]SettleCandidate, 0)
	for _, row := range bank {
		candidate := row.Transaction
		if candidate.ID == voidRow.ID {
			continue
		}
		if candidate.Source != store.SourceBankSync || candidate.Pending || candidate.Void || !hasSimpleFINKey(row) {
			continue
		}
		scored, ok := settleCandidate(voidRow, candidate)
		if !ok {
			continue
		}
		candidates = append(candidates, scored)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].DayGapDays != candidates[j].DayGapDays {
			return candidates[i].DayGapDays < candidates[j].DayGapDays
		}
		leftDelta := absInt64(candidates[i].AmountDeltaCents)
		rightDelta := absInt64(candidates[j].AmountDeltaCents)
		if leftDelta != rightDelta {
			return leftDelta < rightDelta
		}
		return candidates[i].Transaction.ID < candidates[j].Transaction.ID
	})
	return candidates
}

// SettleCandidateDate returns the occurred date shown by the activity list.
// Settlement matching uses the posted instant; occurrence claims keep occurred.
func SettleCandidateDate(candidate SettleCandidate) string {
	stamp := candidate.Transaction.TransactionTime
	if stamp <= 0 {
		stamp = candidate.Transaction.PostedTime
	}
	if stamp <= 0 {
		return ""
	}
	return time.Unix(stamp, 0).UTC().Format("2006-01-02")
}
