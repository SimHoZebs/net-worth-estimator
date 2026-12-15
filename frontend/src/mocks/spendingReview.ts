import type { SpendingActivity } from "@/api/generated/model/spendingActivity.ts";
import type { SpendingActivityRow } from "@/api/generated/model/spendingActivityRow.ts";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";

/** Server-shaped fixtures for GET /v1/spending-review. Builders only
 * assemble wire rows; selection and aggregation stay backend-owned. */
export function spendingRow(
	transactionId: string,
	overrides: Partial<SpendingActivityRow> = {},
): SpendingActivityRow {
	return {
		transactionId,
		date: "2026-11-10",
		sortDate: "2026-11-10T00:00:00Z",
		name: transactionId,
		direction: "out",
		flow: "expense",
		amount: 10,
		spendingAmount: 10,
		spendingAmountUnknown: false,
		amountKnown: true,
		pending: false,
		sourceAccountId: "card",
		destinations: [],
		...overrides,
	};
}

export function spendingActivity(
	overrides: Partial<SpendingActivity> = {},
): SpendingActivity {
	return {
		spending: [],
		cashPayments: [],
		total: 0,
		byCard: [],
		cashPaymentsTotal: 0,
		count: 0,
		...overrides,
	};
}

export function spendingReviewFixture(
	overrides: Partial<SpendingReview> = {},
): SpendingReview {
	return {
		revision: "synthetic",
		anchor: "2026-11-30",
		cashAsOf: "2026-11-30",
		periodKind: "paycheck",
		periodStart: "2026-10-30",
		periodEnd: "2026-11-29",
		through: "2026-11-30",
		total: 0,
		count: 0,
		groups: [],
		uncategorized: {
			total: 0,
			count: 0,
			average: null,
			typical: null,
			transactionIds: [],
		},
		merchants: [],
		recurring: [],
		activity: spendingActivity(),
		anchoredActivity: [],
		...overrides,
	};
}
