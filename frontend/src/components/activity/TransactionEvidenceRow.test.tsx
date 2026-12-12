import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { TransactionEvidenceRow } from "./TransactionEvidenceRow.tsx";
import { TransactionTable } from "./TransactionTable.tsx";

function savedTransaction(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "t1",
		name: "Phone Payment",
		kind: "transaction",
		amount: 85,
		amountKnown: true,
		fromId: "checking",
		toId: null,
		destinations: [],
		startDate: "2026-09-03",
		...overrides,
	};
}

function renderRow(row: ReactNode) {
	render(<TransactionTable caption="Test evidence.">{row}</TransactionTable>);
	return screen.getByRole("row");
}

describe("TransactionEvidenceRow", () => {
	it("derives outflow from a saved transaction with a source account", () => {
		const row = renderRow(
			<TransactionEvidenceRow transaction={savedTransaction()} />,
		);
		expect(row.textContent).toContain("Phone Payment");
		expect(row.textContent).toContain("Sep 3, 2026");
		expect(row.textContent).toContain("−$85.00");
	});

	it("derives inflow when the saved transaction has no source account", () => {
		const row = renderRow(
			<TransactionEvidenceRow
				transaction={savedTransaction({
					fromId: null,
					toId: "checking",
					destinations: ["checking"],
					amount: 100,
				})}
			/>,
		);
		expect(row.textContent).toContain("+$100.00");
	});

	it("lets an explicit inflow override the derived direction", () => {
		const row = renderRow(
			<TransactionEvidenceRow transaction={savedTransaction()} inflow />,
		);
		expect(row.textContent).toContain("+$85.00");
	});

	it("shows Varies for unknown amounts and an unsigned zero", () => {
		const varies = renderRow(
			<TransactionEvidenceRow
				transaction={savedTransaction({ amountKnown: false })}
			/>,
		);
		expect(varies.textContent).toContain("−Varies");
	});

	it("renders an unsigned zero amount", () => {
		const row = renderRow(
			<TransactionEvidenceRow transaction={savedTransaction({ amount: 0 })} />,
		);
		expect(row.textContent).toContain("$0.00");
		expect(row.textContent).not.toContain("+$0.00");
		expect(row.textContent).not.toContain("−$0.00");
	});

	it("falls back to the supplied title, date, and amount without a transaction", () => {
		const row = renderRow(
			<TransactionEvidenceRow
				title="Fallback Payment"
				date="2026-10-03"
				amount="86.50"
			/>,
		);
		expect(row.textContent).toContain("Fallback Payment");
		expect(row.textContent).toContain("Oct 3, 2026");
		expect(row.textContent).toContain("−$86.50");
	});
});
