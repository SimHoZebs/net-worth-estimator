import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import { PaycheckSection } from "./PaycheckSection.tsx";

function bill(
	id: string,
	name: string,
	date: string,
	amount: number | null,
	status: SafeSpendingBill["status"],
): SafeSpendingBill {
	return {
		id,
		name,
		date,
		amount,
		status,
		accountId: "checking",
		scheduleId: null,
		transactionId: null,
		actualDate: null,
	};
}

function paycheck(bills: SafeSpendingBill[]): SafeSpendingPaycheck {
	return {
		date: "2026-11-30",
		periodEnd: "2026-12-29",
		amount: 7449.65,
		received: false,
		statements: [],
		billsTotal: null,
		billsPaid: null,
		billsScheduled: null,
		bills,
		savingsGoal: 500,
		left: null,
		cashLow: null,
		purchases: [],
		purchasesTotal: 0,
	};
}

function renderSection(bills: SafeSpendingBill[]) {
	return render(
		<PaycheckSection paycheck={paycheck(bills)} accounts={[]} cardOrder={[]} />,
	);
}

describe("per-paycheck bill list", () => {
	it("lists scheduled bills then paid bills with due date, name, amount and pending marker", () => {
		renderSection([
			bill("rent", "Rent", "2026-12-14", 1200, "unpaid"),
			bill("card-hold", "Card hold", "2026-12-03", 85.5, "pending"),
			bill("gym", "Gym", "2026-12-01", 30, "unpaid"),
			bill("insurance", "Insurance", "2026-12-05", 210.75, "paid"),
		]);

		const scheduledHeading = screen.getByRole("heading", {
			name: "Bills scheduled",
		});
		const paidHeading = screen.getByRole("heading", { name: "Bills paid" });
		expect(scheduledHeading).toBeTruthy();
		expect(paidHeading).toBeTruthy();
		// Bills scheduled renders before Bills paid.
		expect(
			scheduledHeading.compareDocumentPosition(paidHeading) &
				Node.DOCUMENT_POSITION_FOLLOWING,
		).toBeTruthy();

		const scheduled = screen.getByRole("list", { name: "Bills scheduled" });
		const paid = screen.getByRole("list", { name: "Bills paid" });

		// two unpaid bills in the scheduled group, in date order as served
		expect(within(scheduled).getAllByRole("listitem")).toHaveLength(2);
		const gym = within(scheduled).getByTestId("paycheck-bill-gym");
		expect(within(gym).getByText("Dec 1")).toBeTruthy();
		expect(within(gym).getByText("Gym")).toBeTruthy();
		expect(within(gym).getByText("$30.00")).toBeTruthy();
		const rent = within(scheduled).getByTestId("paycheck-bill-rent");
		expect(within(rent).getByText("Dec 14")).toBeTruthy();
		expect(within(rent).getByText("Rent")).toBeTruthy();
		expect(within(rent).getByText("$1,200.00")).toBeTruthy();

		// one paid and one pending bill in the paid group
		expect(within(paid).getAllByRole("listitem")).toHaveLength(2);
		const insurance = within(paid).getByTestId("paycheck-bill-insurance");
		expect(within(insurance).getByText("Dec 5")).toBeTruthy();
		expect(within(insurance).getByText("Insurance")).toBeTruthy();
		expect(within(insurance).getByText("$210.75")).toBeTruthy();
		expect(within(insurance).queryByText("Pending")).toBeNull();
		const hold = within(paid).getByTestId("paycheck-bill-card-hold");
		expect(within(hold).getByText("Dec 3")).toBeTruthy();
		expect(within(hold).getByText("Card hold")).toBeTruthy();
		expect(within(hold).getByText("$85.50")).toBeTruthy();
		// pending marker on the pending row only
		expect(within(hold).getByText("Pending")).toBeTruthy();
		expect(within(scheduled).queryByText("Pending")).toBeNull();
	});

	it("omits an empty group", () => {
		renderSection([bill("rent", "Rent", "2026-12-14", 1200, "unpaid")]);
		expect(screen.getByRole("list", { name: "Bills scheduled" })).toBeTruthy();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
		expect(screen.queryByRole("heading", { name: "Bills paid" })).toBeNull();
	});

	it("renders no list when the paycheck has no bills", () => {
		renderSection([]);
		expect(screen.queryByRole("list", { name: "Bills scheduled" })).toBeNull();
		expect(screen.queryByRole("list", { name: "Bills paid" })).toBeNull();
		expect(
			screen.queryByRole("heading", { name: "Bills scheduled" }),
		).toBeNull();
		expect(screen.queryByRole("heading", { name: "Bills paid" })).toBeNull();
	});

	it("reads a null amount as Unavailable", () => {
		renderSection([
			bill("mystery", "Mystery bill", "2026-12-14", null, "unknown"),
		]);
		const row = screen.getByTestId("paycheck-bill-mystery");
		expect(within(row).getByText("Unavailable")).toBeTruthy();
		// unknown status counts as scheduled
		expect(screen.getByRole("list", { name: "Bills scheduled" })).toBeTruthy();
	});
});
