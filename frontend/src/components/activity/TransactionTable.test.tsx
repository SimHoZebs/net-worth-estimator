import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { TransactionItemRow } from "./TransactionItem.tsx";
import { TransactionTable } from "./TransactionTable.tsx";

describe("transaction table header alignment", () => {
	it("keeps every body row aligned with the header row", () => {
		const { container } = render(
			<TransactionTable
				caption="Transactions with dates and amounts."
				showHeaders
			>
				<TransactionItemRow
					date={<time dateTime="2026-03-06">Mar 6, 2026</time>}
					icon={null}
					tone="outflow"
					title="Home renovation"
					amount="-$100.00"
					actionLabel="View Home renovation on Mar 6, 2026"
					onSelect={() => {}}
				/>
				<TransactionItemRow
					readOnly
					date={<time dateTime="2026-03-07">Mar 7, 2026</time>}
					icon={null}
					tone="outflow"
					title="Groceries"
					amount="-$40.00"
				/>
			</TransactionTable>,
		);

		const headerCells = container.querySelectorAll("thead tr > *");
		expect(headerCells).toHaveLength(3);

		const bodyRows = Array.from(container.querySelectorAll("tbody tr"));
		expect(bodyRows).toHaveLength(2);
		for (const row of bodyRows) {
			expect(row.children).toHaveLength(headerCells.length);
			expect(row.querySelectorAll("td")).toHaveLength(2);
			expect(row.querySelectorAll("th")).toHaveLength(1);
			expect(row.querySelector("th button")).toBeNull();
		}
	});
});
