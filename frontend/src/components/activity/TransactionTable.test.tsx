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
