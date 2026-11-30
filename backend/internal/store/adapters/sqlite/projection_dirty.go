package sqlite

// Dirty marking is coarse: any authoritative write invalidates the whole
// projection window and advances its revision.
func (s *sqliteStore) markDirty() error {
	_, err := s.MarkProjectionDirty()
	return err
}

// syncPlanDirtiesProjection preserves the effective pre-flatten invalidation
// predicate without computing or threading a date. Only a positive checkpoint
// instant or a positive posted/transaction instant on an upsert or conversion
// changes the projection; observation and void directives alone do not.
func syncPlanDirtiesProjection(checkpoints []SyncCheckpoint, directives []BankDirective) bool {
	for _, checkpoint := range checkpoints {
		if checkpoint.ObservedAt > 0 {
			return true
		}
	}
	for _, directive := range directives {
		switch {
		case directive.Upsert != nil:
			if directive.Upsert.Transaction.PostedTime > 0 || directive.Upsert.Transaction.TransactionTime > 0 {
				return true
			}
		case directive.Convert != nil:
			if directive.Convert.Transaction.PostedTime > 0 || directive.Convert.Transaction.TransactionTime > 0 {
				return true
			}
		}
	}
	return false
}
