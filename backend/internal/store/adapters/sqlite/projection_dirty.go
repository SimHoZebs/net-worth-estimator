package sqlite

import (
	"time"
)

// Dirty marking is coarse: any authoritative write invalidates the whole
// projection window. The optional instants are accepted so existing callers
// need no date bookkeeping; the flag itself carries no date.

func (s *sqliteStore) markDirty(_ ...int64) error {
	_, err := s.MarkProjectionDirty()
	return err
}

func (s *sqliteStore) markDirtyStart() error {
	return s.markDirty()
}

// dirtyDay maps a YYYY-MM-DD date to its UTC midnight instant, or zero.
func dirtyDay(day string) int64 {
	if day == "" {
		return 0
	}
	moment, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	return moment.UTC().Unix()
}

// dirtyTransaction returns the earlier of a transaction's two stored times.
func dirtyTransaction(postedTime, transactionTime int64) int64 {
	if postedTime <= 0 {
		return transactionTime
	}
	if transactionTime <= 0 || transactionTime >= postedTime {
		return postedTime
	}
	return transactionTime
}

// dirtyFromSync returns the earliest affected instant across sync
// checkpoints and bank directives. Zero when the plan is empty.
func dirtyFromSync(checkpoints []SyncCheckpoint, directives []BankDirective) (int64, bool) {
	earliest := int64(0)
	note := func(unix int64) {
		if unix <= 0 {
			return
		}
		if earliest == 0 || unix < earliest {
			earliest = unix
		}
	}
	for _, checkpoint := range checkpoints {
		note(checkpoint.ObservedAt)
	}
	for _, directive := range directives {
		switch {
		case directive.Upsert != nil:
			note(directive.Upsert.Transaction.PostedTime)
			note(directive.Upsert.Transaction.TransactionTime)
		case directive.Convert != nil:
			note(directive.Convert.Transaction.PostedTime)
			note(directive.Convert.Transaction.TransactionTime)
		}
	}
	if earliest == 0 {
		return 0, false
	}
	return earliest, true
}
