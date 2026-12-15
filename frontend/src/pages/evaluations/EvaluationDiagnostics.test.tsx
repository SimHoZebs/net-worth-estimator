import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { EvaluationDiagnostics } from "./EvaluationDiagnostics.tsx";

describe("EvaluationDiagnostics related transactions", () => {
	it("renders the message with no ids and does not import saved transactions", () => {
		render(
			<EvaluationDiagnostics
				diagnostics={[
					{
						code: "transaction-fulfillment.transaction.missing",
						severity: "warning",
						message: "A selected transaction no longer exists.",
						relatedTransactionIds: ["tx-gone", "raw-unknown-id"],
					},
				]}
			/>,
		);
		const text = screen.getByText(
			/A selected transaction no longer exists/,
		).textContent;
		expect(text).toContain("A selected transaction no longer exists.");
		expect(text).not.toContain("tx-gone");
		expect(text).not.toContain("raw-unknown-id");
		expect(text).not.toContain("Transactions:");
		expect(screen.getByText(/1 source or configuration issue/)).toBeTruthy();

		const sources = import.meta.glob<string>(
			["./EvaluationDiagnostics.tsx", "./FinancialIndependenceModal.tsx"],
			{ query: "?raw", import: "default", eager: true },
		);
		expect(Object.keys(sources).sort()).toEqual([
			"./EvaluationDiagnostics.tsx",
			"./FinancialIndependenceModal.tsx",
		]);
		for (const source of Object.values(sources)) {
			expect(source).not.toMatch(/useSavedTransactions\s*\(/);
			expect(source).not.toMatch(/from\s+["'][^"']*state\/savedState/);
		}
	});
});
