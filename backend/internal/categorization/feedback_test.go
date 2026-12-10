package categorization

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/judgment"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type fakeJournalStore struct {
	rows []types.CategoryFeedback
	err  error
}

func (f *fakeJournalStore) ListCategoryFeedback(after string, limit int) ([]types.CategoryFeedback, error) {
	if f.err != nil {
		return nil, f.err
	}
	base := int64(0)
	if after != "" {
		var err error
		base, err = parseStoreCursor(after)
		if err != nil {
			return nil, err
		}
	}
	out := []types.CategoryFeedback{}
	for _, row := range f.rows {
		if row.Seq <= base {
			continue
		}
		out = append(out, row)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func parseStoreCursor(after string) (int64, error) {
	return strconv.ParseInt(after, 10, 64)
}

func journalRow(seq int64, transactionID, action string, category *string, name, direction string, createdAt int64) types.CategoryFeedback {
	return types.CategoryFeedback{
		Seq: seq, ID: fmt.Sprintf("%020d", seq),
		TransactionID: transactionID, Action: action, Category: category,
		Name: name, Direction: direction,
		Facts:     &types.TransactionFacts{Description: name, Amount: "-42.00", Currency: "USD", PostedTime: createdAt},
		CreatedAt: createdAt,
	}
}

func categoryKey(value string) *string { return &value }

func fixedJournalSource(store journalStore, now time.Time) *journalFeedbackSource {
	source := newJournalFeedbackSource(store, "owner-1")
	source.now = func() time.Time { return now }
	return source
}

var journalNow = time.Unix(1785628800, 0)

func matured(at time.Time) int64 { return at.Add(-judgment.FeedbackQuarantine).Unix() }

func TestJournalPageDeliversMaturedAssign(t *testing.T) {
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	// A legacy group assignment confirms the group kind and is neutral on
	// its own group's leaves: the emitted gas leaf is neither confirmed
	// nor rejected.
	if len(page.Feedback) != 1 {
		t.Fatalf("feedback=%+v", page.Feedback)
	}
	item := page.Feedback[0]
	if item.EventID != "00000000000000000001:00" || item.RunID != CategoryFeedbackRunID || item.Action != "confirm" {
		t.Fatalf("item=%+v", item)
	}
	if item.Request.Kind != "category:TRANSPORTATION" {
		t.Fatalf("request=%+v", item.Request)
	}
	if page.Cursor != item.EventID {
		t.Fatalf("cursor=%q", page.Cursor)
	}
	if source.Owner() != "categorization:owner-1" {
		t.Fatalf("owner=%q", source.Owner())
	}
}

func TestJournalPageQuarantineBoundary(t *testing.T) {
	mature := journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow))
	held := journalRow(2, "txn-2", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)+1)
	source := fixedJournalSource(&fakeJournalStore{rows: []types.CategoryFeedback{mature, held}}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	// The matured row delivers whole (confirm group only; its gas leaf
	// stays neutral); the one-second-young row holds the cursor behind
	// it instead of training early.
	if len(page.Feedback) != 1 || page.Feedback[0].EventID != "00000000000000000001:00" {
		t.Fatalf("feedback=%+v", page.Feedback)
	}
	if page.Cursor != "00000000000000000001:00" {
		t.Fatalf("cursor advanced past a fresh row=%q", page.Cursor)
	}
	next, err := source.Page(page.Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Feedback) != 0 || next.Cursor != page.Cursor {
		t.Fatalf("fresh row leaked=%+v cursor=%q", next.Feedback, next.Cursor)
	}
}

func TestJournalPageSupersessionMatrix(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second string
		wantAssign    *string // nil means the surviving row is a clear
		wantConfirms  int
		wantRejects   int
	}{
		{"assignAssign", types.CategoryFeedbackAssign, types.CategoryFeedbackAssign, categoryKey(types.CategoryEntertainment), 1, 2},
		{"assignClear", types.CategoryFeedbackAssign, types.CategoryFeedbackClear, nil, 0, 4},
		{"clearAssign", types.CategoryFeedbackClear, types.CategoryFeedbackAssign, categoryKey(types.CategoryFoodAndDrink), 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []types.CategoryFeedback{
				journalRow(1, "txn-1", tc.first, categoryKey(types.CategoryTransportation), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
				journalRow(2, "txn-1", tc.second, tc.wantAssign, "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
			}
			// A clear row carries the removed key; the want category for
			// the surviving assign is the asserted label.
			if tc.second == types.CategoryFeedbackClear {
				removed := types.CategoryTransportation
				rows[1].Category = &removed
			}
			source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
			page, err := source.Page("", 200)
			if err != nil {
				t.Fatal(err)
			}
			confirms, rejects := 0, 0
			for _, item := range page.Feedback {
				if got := item.EventID[:20]; got != "00000000000000000002" {
					t.Fatalf("superseded row trained=%+v", page.Feedback)
				}
				switch item.Action {
				case "confirm":
					confirms++
				case "reject":
					rejects++
				default:
					t.Fatalf("action=%q", item.Action)
				}
			}
			if confirms != tc.wantConfirms || rejects != tc.wantRejects {
				t.Fatalf("confirms=%d rejects=%d feedback=%+v", confirms, rejects, page.Feedback)
			}
			if page.Cursor != page.Feedback[len(page.Feedback)-1].EventID {
				t.Fatalf("cursor=%q", page.Cursor)
			}
		})
	}
}

func TestJournalPageClearExpandsToRejects(t *testing.T) {
	removed := types.CategoryTransportation
	rows := []types.CategoryFeedback{
		journalRow(7, "txn-7", types.CategoryFeedbackClear, &removed, "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 2 {
		t.Fatalf("feedback=%+v", page.Feedback)
	}
	item := page.Feedback[0]
	if item.Action != "reject" || item.EventID != "00000000000000000007:00" || item.RunID != CategoryFeedbackRunID {
		t.Fatalf("item=%+v", item)
	}
	if item.Request.Kind != "category:TRANSPORTATION" {
		t.Fatalf("request=%+v", item.Request)
	}
	if page.Feedback[1].Action != "reject" || page.Feedback[1].Request.Kind != "category:TRANSPORTATION_GAS" {
		t.Fatalf("clear did not reject the gas leaf: %+v", page.Feedback[1])
	}
}

func TestJournalPageNilClearExpandsToNothing(t *testing.T) {
	rows := []types.CategoryFeedback{
		journalRow(8, "txn-8", types.CategoryFeedbackClear, nil, "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 0 {
		t.Fatalf("nil-clear trained: %+v", page.Feedback)
	}
	// The trailing zero-item row still advances the checkpoint past
	// itself, so delivery does not stall on it forever.
	if page.Cursor != "00000000000000000008:00" {
		t.Fatalf("cursor=%q, want watermark past the zero-item row", page.Cursor)
	}
}

// TestJournalPageZeroItemRowsAdvanceWatermark: a latest row whose snapshot
// emits no requests expands to zero items; the checkpoint advances past
// it (trailing case) and delivery continues with later rows (middle case).
func TestJournalPageZeroItemRowsAdvanceWatermark(t *testing.T) {
	signalFree := journalRow(5, "txn-free", types.CategoryFeedbackAssign, categoryKey(types.CategoryFoodAndDrinkGroceries), "XYZQ PLACE", "out", matured(journalNow))
	source := fixedJournalSource(&fakeJournalStore{rows: []types.CategoryFeedback{signalFree}}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 0 || page.Cursor != "00000000000000000005:00" {
		t.Fatalf("trailing zero-item row stalled checkpoint=%+v cursor=%q", page.Feedback, page.Cursor)
	}
	// With a deliverable row after it, the same page delivers that row and
	// the cursor lands on its item, past the zero-item row.
	rows := []types.CategoryFeedback{
		signalFree,
		journalRow(6, "txn-6", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportationGas), "SHELL OIL", "out", matured(journalNow)),
	}
	source = fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err = source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 1 || page.Feedback[0].EventID != "00000000000000000006:00" || page.Cursor != "00000000000000000006:00" {
		t.Fatalf("zero-item row blocked later delivery=%+v cursor=%q", page.Feedback, page.Cursor)
	}
}

func TestJournalPageOrderingAndSubIDs(t *testing.T) {
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryEntertainment), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
		journalRow(2, "txn-2", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	full, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Feedback) != 4 {
		t.Fatalf("feedback=%+v", full.Feedback)
	}
	// Every emitted ID belongs to its page interval and orders strictly.
	previous := ""
	for _, item := range full.Feedback {
		if item.EventID <= previous || item.EventID <= "" || item.EventID > full.Cursor {
			t.Fatalf("unordered interval item=%+v cursor=%q", item, full.Cursor)
		}
		previous = item.EventID
	}
	first, err := source.Page("", 2)
	if err != nil {
		t.Fatal(err)
	}
	// Row-atomic: the first row (3 items: confirm its group, reject the
	// other group and its leaf, neutral on its own streaming leaf)
	// exceeds the limit of 2 and is emitted whole.
	if len(first.Feedback) != 3 || first.Cursor != full.Feedback[2].EventID {
		t.Fatalf("first=%+v", first)
	}
	second, err := source.Page(first.Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Feedback) != 1 || second.Feedback[0].EventID != full.Feedback[3].EventID || second.Cursor != full.Cursor {
		t.Fatalf("second=%+v full=%+v", second, full)
	}
}

func TestJournalPageCursorSkipsSuperseded(t *testing.T) {
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryMedical), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
		journalRow(2, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryEntertainment), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 3 {
		t.Fatalf("feedback=%+v", page.Feedback)
	}
	// The cursor advanced past the absorbed sequence in one page.
	if page.Cursor != "00000000000000000002:02" {
		t.Fatalf("cursor=%q", page.Cursor)
	}
	// A later page resumes past both sequences without redelivery.
	again, err := source.Page(page.Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Feedback) != 0 || again.Cursor != page.Cursor {
		t.Fatalf("redelivery=%+v cursor=%q", again.Feedback, again.Cursor)
	}
}

func TestJournalPageWatermarkAbsorbsTrailingSuperseded(t *testing.T) {
	old := matured(journalNow)
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryMedical), "SHELL OIL", "out", old),
		journalRow(2, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", old),
		// The newest mind is still young, so nothing may train yet.
		journalRow(3, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryFoodAndDrink), "SHELL OIL", "out", journalNow.Unix()),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 0 {
		t.Fatalf("young label trained=%+v", page.Feedback)
	}
	// Superseded rows are absorbed by advancing past them; the cursor
	// still stays behind the unmatured tail.
	if page.Cursor != "00000000000000000002:00" {
		t.Fatalf("cursor=%q", page.Cursor)
	}
	held, err := source.Page(page.Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(held.Feedback) != 0 || held.Cursor != page.Cursor {
		t.Fatalf("held=%+v cursor=%q", held.Feedback, held.Cursor)
	}
}

func TestJournalPageTrainingGatePausesDelivery(t *testing.T) {
	t.Setenv("ML_TRAINING", "0")
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) != 0 || page.Cursor != "" {
		t.Fatalf("gate ignored=%+v", page)
	}
}

func TestJournalPageLeafAssignConfirmsLeafExcludingGroup(t *testing.T) {
	// A leaf assignment confirms the leaf kind. Its own group is excluded
	// from the rejects: neutral, neither confirmed nor rejected.
	rows := []types.CategoryFeedback{
		journalRow(11, "txn-leaf", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportationGas), "SHELL OIL NETFLIX", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, item := range page.Feedback {
		kinds[item.Request.Kind] = item.Action
	}
	if kinds["category:TRANSPORTATION_GAS"] != "confirm" {
		t.Fatalf("leaf assign did not confirm the leaf: %+v", page.Feedback)
	}
	if _, present := kinds["category:TRANSPORTATION"]; present {
		t.Fatalf("leaf assign must exclude its own group: %+v", page.Feedback)
	}
	if kinds["category:ENTERTAINMENT"] != "reject" || kinds["category:ENTERTAINMENT_STREAMING"] != "reject" {
		t.Fatalf("leaf assign did not reject other emitted kinds: %+v", page.Feedback)
	}
	if page.Feedback[0].EventID != "00000000000000000011:00" || page.Feedback[0].Action != "confirm" {
		t.Fatalf("confirm must take slot 00: %+v", page.Feedback[0])
	}
}

func TestJournalPageLeafClearRejectsItsGroup(t *testing.T) {
	// Clearing a leaf rejects every emitted kind, including the leaf's group.
	removed := types.CategoryFoodAndDrinkGroceries
	rows := []types.CategoryFeedback{
		journalRow(12, "txn-clear", types.CategoryFeedbackClear, &removed, "WHOLE FOODS NETFLIX", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Feedback) == 0 {
		t.Fatal("leaf clear emitted nothing")
	}
	foundGroup := false
	for _, item := range page.Feedback {
		if item.Action != "reject" {
			t.Fatalf("clear confirmed something: %+v", item)
		}
		if item.Request.Kind == "category:FOOD_AND_DRINK" {
			foundGroup = true
		}
	}
	if !foundGroup {
		t.Fatalf("leaf clear did not reject its group: %+v", page.Feedback)
	}
}

// TestExpandJournalRowBankFeesLeafConfirmsLeafContiguously: a
// BANK_FEES_CHARGES assignment on a fee descriptor confirms the learner's
// BANK_FEES_CHARGES leaf kind, excludes its BANK_FEES group, and the
// confirm and reject slots stay contiguous (00, 01, 02) for the row.
func TestExpandJournalRowBankFeesLeafConfirmsLeafContiguously(t *testing.T) {
	for _, descriptor := range []string{"ANNUAL MEMBERSHIP FEE", "LATE FEE"} {
		name := descriptor + " SHELL OIL"
		row := journalRow(21, "txn-fee", types.CategoryFeedbackAssign, categoryKey(types.CategoryBankFeesCharges), name, "out", matured(journalNow))
		items := expandJournalRow(row)
		if len(items) != 3 {
			t.Fatalf("%s: items=%+v, want confirm BANK_FEES_CHARGES plus transport rejects", descriptor, items)
		}
		confirm := items[0]
		if confirm.Action != "confirm" || confirm.Request.Kind != "category:BANK_FEES_CHARGES" || confirm.EventID != "00000000000000000021:00" {
			t.Fatalf("%s: confirm=%+v", descriptor, confirm)
		}
		wantRejects := []string{"category:TRANSPORTATION", "category:TRANSPORTATION_GAS"}
		for slot, want := range wantRejects {
			reject := items[slot+1]
			if reject.Action != "reject" || reject.Request.Kind != want || reject.EventID != fmt.Sprintf("00000000000000000021:%02d", slot+1) {
				t.Fatalf("%s: reject=%+v (slots must stay contiguous)", descriptor, reject)
			}
		}
	}
}

// TestJournalPageRowAtomicSmallLimits: with limits smaller than one row,
// pages flush only whole journal rows (a lone oversized row is emitted
// whole), and concatenating every page yields the full delivery with no
// skipped or duplicated slots and cursors only at row boundaries.
func TestJournalPageRowAtomicSmallLimits(t *testing.T) {
	removed := types.CategoryFoodAndDrinkGroceries
	rows := []types.CategoryFeedback{
		// Leaf assign: confirms the leaf, excludes its group, rejects the
		// other group's kinds.
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryEntertainmentStreaming), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
		// Leaf clear: rejects every emitted kind.
		journalRow(2, "txn-2", types.CategoryFeedbackClear, &removed, "WHOLE FOODS NETFLIX", "out", matured(journalNow)),
		journalRow(3, "txn-3", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	full, err := source.Page("", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Feedback) != 8 {
		t.Fatalf("full=%+v", full.Feedback)
	}
	for _, limit := range []int{1, 2, 3} {
		var got []judgment.Feedback
		cursor := ""
		for pageCount := 0; pageCount < 10; pageCount++ {
			page, err := source.Page(cursor, limit)
			if err != nil {
				t.Fatal(err)
			}
			// A page never ends inside a journal row: its last item is
			// that row's final slot in the full delivery.
			if len(page.Feedback) > 0 {
				lastSeq := page.Feedback[len(page.Feedback)-1].EventID[:20]
				finalSlot := full.Feedback[0].EventID
				for _, item := range full.Feedback {
					if item.EventID[:20] == lastSeq {
						finalSlot = item.EventID
					}
				}
				if page.Cursor != finalSlot {
					t.Fatalf("limit %d: page ended mid-row at %q, want row-final %q (%+v)", limit, page.Cursor, finalSlot, page.Feedback)
				}
			}
			got = append(got, page.Feedback...)
			if page.Cursor == cursor {
				break
			}
			cursor = page.Cursor
			if pageCount == 9 {
				t.Fatalf("limit %d: paging did not terminate", limit)
			}
		}
		if len(got) != len(full.Feedback) {
			t.Fatalf("limit %d: got %d items, want %d (%+v)", limit, len(got), len(full.Feedback), got)
		}
		for i := range full.Feedback {
			if got[i].EventID != full.Feedback[i].EventID || got[i].Action != full.Feedback[i].Action || got[i].Request.Kind != full.Feedback[i].Request.Kind {
				t.Fatalf("limit %d item %d: got %+v want %+v", limit, i, got[i], full.Feedback[i])
			}
		}
	}
}

// TestJournalPageDropsLegacyStraddledRowRemainder: a cursor left inside a
// row by an older splitting page drops that row's remainder and advances
// past the row; the already-delivered prefix is not redelivered and the
// remainder is not trained. A trailing straddled row advances the
// checkpoint past itself via the watermark.
func TestJournalPageDropsLegacyStraddledRowRemainder(t *testing.T) {
	rows := []types.CategoryFeedback{
		journalRow(1, "txn-1", types.CategoryFeedbackAssign, categoryKey(types.CategoryEntertainment), "NETFLIX WHOLE FOODS", "out", matured(journalNow)),
		journalRow(2, "txn-2", types.CategoryFeedbackAssign, categoryKey(types.CategoryTransportation), "SHELL OIL", "out", matured(journalNow)),
	}
	source := fixedJournalSource(&fakeJournalStore{rows: rows}, journalNow)
	page, err := source.Page("00000000000000000001:00", 200)
	if err != nil {
		t.Fatal(err)
	}
	// Row 1 remainder (slots 01+) is dropped; only row 2 delivers.
	if len(page.Feedback) != 1 || page.Feedback[0].EventID != "00000000000000000002:00" || page.Cursor != "00000000000000000002:00" {
		t.Fatalf("straddle=%+v cursor=%q", page.Feedback, page.Cursor)
	}
	next, err := source.Page(page.Cursor, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Feedback) != 0 || next.Cursor != page.Cursor {
		t.Fatalf("redelivery=%+v cursor=%q", next.Feedback, next.Cursor)
	}
	// Trailing straddle: nothing emits, and the watermark (the row's last
	// slot under the current expansion) advances the checkpoint.
	trailing := fixedJournalSource(&fakeJournalStore{rows: rows[:1]}, journalNow)
	held, err := trailing.Page("00000000000000000001:00", 200)
	if err != nil {
		t.Fatal(err)
	}
	// Row 1 now expands to 3 slots (confirm group, reject food group,
	// reject groceries leaf), so the watermark is its last slot.
	if len(held.Feedback) != 0 || held.Cursor != "00000000000000000001:02" {
		t.Fatalf("trailing straddle=%+v cursor=%q", held.Feedback, held.Cursor)
	}
}

func TestJournalPageRejectsMalformedCursor(t *testing.T) {
	source := fixedJournalSource(&fakeJournalStore{}, journalNow)
	for _, after := range []string{"bogus", "1", "00000000000000000001", "00000000000000000001:1", "00000000000000000001:00:00"} {
		if _, err := source.Page(after, 200); err == nil {
			t.Fatalf("cursor %q was accepted", after)
		}
	}
}
