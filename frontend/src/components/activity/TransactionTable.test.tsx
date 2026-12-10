import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { TransactionItemRow } from "./TransactionItem.tsx";
import {
	TransactionGroupHeader,
	TransactionTable,
} from "./TransactionTable.tsx";

describe("transaction table header alignment", () => {
	it("keeps every body row aligned with the header row", () => {
		const { container } = render(
			<TransactionTable caption="Transactions grouped by date." showHeaders>
				<TransactionGroupHeader>Mar 6, 2026</TransactionGroupHeader>
				<TransactionItemRow
					icon={null}
					tone="outflow"
					title="Home renovation"
					amount="-$100.00"
					actionLabel="View Home renovation on Mar 6, 2026"
					onSelect={() => {}}
				/>
				<TransactionItemRow
					readOnly
					icon={null}
					tone="outflow"
					title="Groceries"
					amount="-$40.00"
				/>
			</TransactionTable>,
		);

		const headerCells = container.querySelectorAll("thead tr > *");
		expect(headerCells).toHaveLength(2);

		const bodyRows = Array.from(container.querySelectorAll("tbody tr"));
		expect(bodyRows).toHaveLength(3);
		const dataRows = bodyRows.filter((row) =>
			row.querySelector("[data-transaction-icon]"),
		);
		expect(dataRows).toHaveLength(2);
		for (const row of dataRows) {
			expect(row.children).toHaveLength(headerCells.length);
			expect(row.querySelectorAll("td")).toHaveLength(1);
			expect(row.querySelectorAll("th")).toHaveLength(1);
		}
		// The open action lives in the row header now that dates are group
		// headers; read-only rows render no button anywhere in the row.
		expect(dataRows[0]?.querySelector("th button")).not.toBeNull();
		expect(dataRows[1]?.querySelector("button")).toBeNull();
	});
});

describe("transaction row stretched hit area", () => {
	it("lifts only interactive descendants so amount and leading text fall through to the stretched open button", () => {
		const { container } = render(
			<TransactionTable caption="Transactions.">
				<TransactionItemRow
					icon={null}
					tone="outflow"
					title="Home renovation"
					leading={
						<button type="button" data-testid="leading-action">
							Leading action
						</button>
					}
					amount={
						<>
							<strong>-$100.00</strong>
							<button type="button">Remove</button>
						</>
					}
					actionLabel="View Home renovation"
					onSelect={() => {}}
				/>
			</TransactionTable>,
		);

		const row = container.querySelector("tbody tr") as HTMLElement;
		// Native interactive elements and tabindex-bearing custom widgets
		// are lifted above the stretched ::after; the open button is excluded.
		for (const selector of [
			"[&_a]",
			"[&_button:not([data-row-open])]",
			"[&_input]",
			"[&_select]",
			"[&_textarea]",
			"[&_label]",
			"[&_summary]",
			"[&_[tabindex]:not([data-row-open])]",
		]) {
			expect(row.className).toContain(`${selector}:relative`);
			expect(row.className).toContain(`${selector}:z-10`);
		}
		expect(row.className).not.toContain("[role=");

		// The amount and leading wrappers stay static so plain text clicks
		// fall through to the stretched open button.
		const amountWrapper = container.querySelector("td strong")
			?.parentElement as HTMLElement;
		expect(amountWrapper.className).not.toContain("relative");
		expect(amountWrapper.className).not.toContain("z-10");
		const leadingWrapper = container.querySelector(
			"[data-testid='leading-action']",
		)?.parentElement as HTMLElement;
		expect(leadingWrapper.className).not.toContain("relative");
		expect(leadingWrapper.className).not.toContain("z-10");
	});
});
