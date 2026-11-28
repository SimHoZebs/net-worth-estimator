import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Transaction } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import {
	draftFromTransaction,
	MoreOptions,
} from "./TransactionDetailSchedule.tsx";

vi.mock("../../state/savedState.ts", () => ({
	useSavedTransactions: () => [
		{ id: "transaction", category: "TRAVEL", categorySource: "user" },
	],
}));

const saved: Transaction = {
	...financialModelFixture.transactions[0]!,
	id: "transaction",
	kind: "transaction",
	category: "TRAVEL",
	categorySource: "user",
	claimScheduleId: "legacy-rule",
};

const draft = {
	...draftFromTransaction(saved, null),
	claimScheduleId: "legacy-rule",
};

function renderOptions(transactionsLoaded: boolean) {
	render(
		<MoreOptions
			savedTransaction={saved}
			transactions={[
				{ ...saved, id: "rule", kind: "schedule", name: "Live rule" },
			]}
			transactionsLoaded={transactionsLoaded}
			draft={draft}
			updateDraft={() => {}}
			locked={false}
			categoryReadOnly={false}
			occurrenceOptions={[]}
			staleClaimName="Legacy rule"
		/>,
	);
}

describe("transaction detail options claim gating", () => {
	it("keeps the stale schedule label visible while canonical rows load", () => {
		renderOptions(false);
		const trigger = screen.getByRole("combobox", {
			name: /Records an occurrence of/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
		expect(trigger.textContent).toContain("Legacy rule");
	});

	it("enables claim targets once canonical rows have loaded", () => {
		renderOptions(true);
		const trigger = screen.getByRole("combobox", {
			name: /Records an occurrence of/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(false);
	});
});
