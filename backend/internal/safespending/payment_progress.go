package safespending

// computePaymentProgress totals the non-card bills in the first ledger
// period and compacts the displayed detail in the same pass. A scheduled
// repayment owned by one tracked card is already represented by the
// separate card section, so it left the served rows during compaction and
// is neither paid cash here nor a bill detail row.
func computePaymentProgress(st *cutState) {
	s := st.s
	paid, unpaid := 0.0, 0.0
	paidKnown, unpaidKnown := true, true

	for _, bill := range s.Bills {
		if bill.Status == "paid" {
			if bill.Date >= s.PeriodStart || (bill.ActualDate != nil && *bill.ActualDate >= s.PeriodStart) {
				addPaymentAmount(&paid, &paidKnown, bill.Amount)
			}
			continue
		}
		addPaymentAmount(&unpaid, &unpaidKnown, bill.Amount)
	}
	if paidKnown {
		s.PaidThisPeriod = money(paid)
	}
	if unpaidKnown {
		s.StillToPayThisPeriod = money(unpaid)
	}
}

func addPaymentAmount(total *float64, known *bool, amount *float64) {
	if amount == nil || *amount < 0 {
		*known = false
		return
	}
	*total += *amount
}
