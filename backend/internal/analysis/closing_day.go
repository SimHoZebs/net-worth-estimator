package analysis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/accountkind"
	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// ClosingDayVersion versions the closing-day detector. A change to the
// payment-matching rule, the interest markers, or the scoring belongs in a
// new version so a recheck refreshes unchanged evidence.
const ClosingDayVersion = "closing-day-v1"

// ClosingDayType is the analysis type for statement closing-day detection.
// The sqlite persistence layer references it to fill unknown card days; it
// lives here so the detector and the fill agree on one spelling.
const ClosingDayType = "closing-day"

type ClosingDay struct{}

func (ClosingDay) Type() string    { return ClosingDayType }
func (ClosingDay) Version() string { return ClosingDayVersion }

// closingDayInterestMarkers are bank descriptor phrases that mark a card
// debit as an interest or finance charge. Interest posts on the closing
// date, so each charge votes for its posted day-of-month.
var closingDayInterestMarkers = []string{"interest charge", "finance charge", "purchase interest"}

// closingDayPaymentWindowDays bounds how far back a payment may reach for
// its most recent close. Closes recur monthly, so a conforming payment is
// always within days of its close; the bound only guards degenerate input.
const closingDayPaymentWindowDays = 35

// closingDaySettled is one bank movement on the card that counts as settled
// evidence: its exact settlement instant, its UTC posted calendar date, its
// signed source amount in cents (positive inflates the card balance toward
// zero, negative deepens what is owed), and its lowercased descriptor text.
// A row with a missing or unparseable amount keeps known=false so a replay
// window naming it stays unknown instead of guessing. A known zero amount
// contributes nothing and keeps the close known.
type closingDaySettled struct {
	id      string
	instant int64
	posted  string
	cents   int64
	known   bool
	text    string
}

// closingDaySettledRows collects the settled USD rows for one bridge
// account. Pending and void rows are excluded, and rows without a settlement
// instant never settle. The settlement instant is the later of the occurred
// and posted instants, falling back to whichever one is positive. Undated
// rows are dropped; unparseable amounts stay as unknown markers for the
// replay gate, while a parsed zero amount stays known and replays as zero.
func closingDaySettledRows(transactions []types.AnalysisTransaction) []closingDaySettled {
	rows := make([]closingDaySettled, 0, len(transactions))
	for _, transaction := range transactions {
		if !domain.AnalysisSettledParticipates(transaction) || transaction.Facts.Currency != "USD" {
			continue
		}
		stamp := max(transaction.Facts.PostedTime, transaction.Facts.OccurredAt)
		if stamp <= 0 {
			continue
		}
		row := closingDaySettled{
			id:      transaction.TransactionID,
			instant: stamp,
			posted:  domain.FormatIsoDate(time.Unix(stamp, 0).UTC()),
			text:    strings.ToLower(strings.TrimSpace(transaction.Facts.Description + " " + transaction.Facts.Payee + " " + transaction.Facts.Memo)),
		}
		amount, err := domain.ParseNumericAmount(transaction.Facts.Amount)
		if err != nil {
			rows = append(rows, row)
			continue
		}
		// An amount money.Cents cannot represent leaves the row unknown
		// (known=false below), never zeroed: an unknown close, not a guess.
		if cents, ok := money.Cents(amount.Value); ok {
			row.cents = cents
			row.known = true
		}
		rows = append(rows, row)
	}
	return rows
}

// closingDayReplay prices what the card owes at the end of closeDate from
// the nearest bank observation plus settled facts between, the same rule as
// card statements: forward from the latest checkpoint at or before the
// close, reverse from the earliest checkpoint after it. It returns the cents
// owed (never negative) and whether the close is known. A close is unknown
// without any observation or with a missing or unparseable amount inside
// the replayed span, never zero and never a guess.
func closingDayReplay(checkpoints []types.AnalysisCheckpoint, rows []closingDaySettled, closeDate string) (int64, bool) {
	closeCut, err := domain.DayCloseUnix(closeDate)
	if err != nil {
		return 0, false
	}
	var before *types.AnalysisCheckpoint
	var after *types.AnalysisCheckpoint
	for i := range checkpoints {
		observed := checkpoints[i].ObservedAt
		if observed <= 0 {
			continue
		}
		if observed <= closeCut {
			if before == nil || observed > before.ObservedAt {
				before = &checkpoints[i]
			}
			continue
		}
		if after == nil || observed < after.ObservedAt {
			after = &checkpoints[i]
		}
	}
	if before != nil {
		total, ok := money.Cents(before.Balance)
		if !ok {
			// Unrepresentable observation: the close prices as unknown,
			// never as a zeroed balance.
			return 0, false
		}
		for _, row := range rows {
			if row.instant <= before.ObservedAt || row.instant > closeCut {
				continue
			}
			if !row.known {
				return 0, false
			}
			total += row.cents
		}
		return max(0, -total), true
	}
	if after == nil {
		return 0, false
	}
	total, ok := money.Cents(after.Balance)
	if !ok {
		return 0, false
	}
	for _, row := range rows {
		if row.instant <= closeCut || row.instant > after.ObservedAt {
			continue
		}
		if !row.known {
			return 0, false
		}
		total -= row.cents
	}
	return max(0, -total), true
}

func closingDayHasMarker(text string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func closingDayMonthDay(posted string) (month string, day int) {
	if len(posted) >= 10 {
		day = 0
		for _, digit := range posted[8:10] {
			day = day*10 + int(digit-'0')
		}
		return posted[:7], day
	}
	return posted, 0
}

// closingDayLastDay returns the number of days in the month containing date.
func closingDayLastDay(month string) int {
	parsed, err := time.Parse("2006-01", month)
	if err != nil {
		return 31
	}
	return time.Date(parsed.Year(), parsed.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Analyze emits at most one finding per candidate account. A candidate is a
// declared credit card or carries a card-kind non-name signal (the bridge
// card type or debt-like balance), so a result is ready before the owner
// confirms the kind. For each candidate day the detector replays the owed
// balance at each of its closes and scores the distinct cycles explained
// by full-balance payments and interest charges. It emits a finding only
// for a single winning day with at least one explained cycle, strong with
// two or more. The finding anchors to one of the account's bank
// transactions so it reuses the existing findings table, claim, withdraw,
// stale, dismissal, and feedback behavior unchanged.
func (ClosingDay) Analyze(ctx context.Context, input types.AnalysisSnapshot) ([]types.AnalysisDetection, error) {
	byAccount := make(map[string][]types.AnalysisTransaction)
	for _, transaction := range input.Transactions {
		if transaction.AccountID == "" {
			continue
		}
		byAccount[transaction.AccountID] = append(byAccount[transaction.AccountID], transaction)
	}
	findings := []types.AnalysisDetection{}
	for _, account := range input.Accounts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		transactions := byAccount[account.AccountID]
		if len(transactions) == 0 {
			continue
		}
		if accountkind.NormalizeCardExtraType(account.Kind) != "credit_card" &&
			!accountkind.CardExtraTypes[accountkind.NormalizeCardExtraType(account.ExtraType)] && !account.DebtLike {
			continue
		}
		if finding, ok := analyzeClosingDayAccount(ctx, account, transactions); ok {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			findings = append(findings, finding)
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].AccountID < findings[j].AccountID })
	return findings, nil
}

func analyzeClosingDayAccount(ctx context.Context, account types.AnalysisAccount, transactions []types.AnalysisTransaction) (types.AnalysisDetection, bool) {
	rows := closingDaySettledRows(transactions)
	owed := map[string]int64{}
	known := map[string]bool{}
	owedAt := func(close string) (int64, bool) {
		if value, ok := known[close]; ok {
			return owed[close], value
		}
		value, ok := closingDayReplay(account.Checkpoints, rows, close)
		owed[close], known[close] = value, ok
		return value, ok
	}
	payCycles := map[int]map[string]string{}
	intCycles := map[int]map[string]bool{}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return types.AnalysisDetection{}, false
		}
		if !row.known {
			continue
		}
		if row.cents > 0 {
			if domain.TransferTextHasExclusionMarker(row.text) {
				continue
			}
			for day := 1; day <= 31; day++ {
				close := cardstatements.LastClosingBefore(day, row.posted)
				closeTime, err := time.Parse("2006-01-02", close)
				if err != nil {
					continue
				}
				postedTime, err := time.Parse("2006-01-02", row.posted)
				if err != nil || postedTime.Sub(closeTime).Hours()/24 > closingDayPaymentWindowDays {
					continue
				}
				balance, ok := owedAt(close)
				if !ok || balance <= 0 || row.cents != balance {
					continue
				}
				if payCycles[day] == nil {
					payCycles[day] = map[string]string{}
				}
				if _, dup := payCycles[day][close]; !dup {
					payCycles[day][close] = row.id
				}
			}
			continue
		}
		if row.cents < 0 && closingDayHasMarker(row.text, closingDayInterestMarkers) {
			// Interest posts on the closing date, so a charge votes for
			// every day whose clamped close in that month is its posted
			// date: a February 28 charge votes for 28 through 31.
			month, postedDay := closingDayMonthDay(row.posted)
			if postedDay == 0 {
				continue
			}
			last := closingDayLastDay(month)
			for day := 1; day <= 31; day++ {
				clamped := day
				if clamped > last {
					clamped = last
				}
				if clamped != postedDay {
					continue
				}
				if intCycles[day] == nil {
					intCycles[day] = map[string]bool{}
				}
				intCycles[day][month] = true
			}
		}
	}
	// score(d) is the number of distinct cycles (months) explained by
	// payment matches or interest charges, so one month never counts twice.
	score := map[int]int{}
	months := map[int]map[string]bool{}
	for day := 1; day <= 31; day++ {
		months[day] = map[string]bool{}
		for close := range payCycles[day] {
			if len(close) >= 7 {
				months[day][close[:7]] = true
			}
		}
		for month := range intCycles[day] {
			months[day][month] = true
		}
		score[day] = len(months[day])
	}
	best, winners := 0, []int{}
	for day := 1; day <= 31; day++ {
		if score[day] == 0 {
			continue
		}
		if score[day] > best {
			best, winners = score[day], []int{day}
		} else if score[day] == best {
			winners = append(winners, day)
		}
	}
	if best < 1 || len(winners) != 1 {
		return types.AnalysisDetection{}, false
	}
	day := winners[0]
	anchor, _ := cardKindAnchor(transactions)
	linkedID := account.LinkedID
	if linkedID == "" {
		linkedID = account.AccountID
	}
	evidence := []types.AnalysisEvidence{}
	closes := make([]string, 0, len(payCycles[day]))
	for close := range payCycles[day] {
		closes = append(closes, close)
	}
	sort.Strings(closes)
	for _, close := range closes {
		paymentID := payCycles[day][close]
		evidence = append(evidence, types.AnalysisEvidence{
			Code:           "closing-day.payment-match",
			Reason:         fmt.Sprintf("A payment of $%.2f posted on %s matches the $%.2f owed at the %s close, supporting day %d.", float64(rowCentsByID(rows, paymentID))/100, rowPostedByID(rows, paymentID), float64(rowCentsByID(rows, paymentID))/100, close, day),
			TransactionIDs: []string{paymentID},
		})
	}
	interestMonths := make([]string, 0, len(intCycles[day]))
	for month := range intCycles[day] {
		interestMonths = append(interestMonths, month)
	}
	sort.Strings(interestMonths)
	for _, month := range interestMonths {
		var interestID, posted string
		for _, row := range rows {
			if row.cents < 0 && closingDayHasMarker(row.text, closingDayInterestMarkers) {
				if m, _ := closingDayMonthDay(row.posted); m == month {
					if interestID == "" || row.id < interestID {
						interestID, posted = row.id, row.posted
					}
				}
			}
		}
		evidence = append(evidence, types.AnalysisEvidence{
			Code:           "closing-day.interest-charge",
			Reason:         fmt.Sprintf("An interest charge posted on %s votes for day %d.", posted, day),
			TransactionIDs: []string{interestID},
		})
	}
	if account.ClosingDay != nil && *account.ClosingDay != day {
		evidence = append(evidence, types.AnalysisEvidence{
			Code:           "closing-day.disagrees",
			Reason:         fmt.Sprintf("The stored closing day is %d but the bank evidence supports day %d.", *account.ClosingDay, day),
			TransactionIDs: []string{anchor},
		})
	}
	strength := "moderate"
	if len(months[day]) >= 2 {
		strength = "strong"
	}
	detected := day
	return types.AnalysisDetection{
		TransactionID: anchor,
		AccountID:     linkedID,
		Kind:          ClosingDayType,
		Strength:      strength,
		Evidence:      evidence,
		ClosingDay:    &detected,
	}, true
}

func rowPostedByID(rows []closingDaySettled, id string) string {
	for _, row := range rows {
		if row.id == id {
			return row.posted
		}
	}
	return ""
}

func rowCentsByID(rows []closingDaySettled, id string) int64 {
	for _, row := range rows {
		if row.id == id {
			return row.cents
		}
	}
	return 0
}
