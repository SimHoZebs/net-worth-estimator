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

describe("schedule amount kind draft", () => {
	const schedule: Transaction = {
		...saved,
		kind: "schedule",
		claimScheduleId: null,
		amount: 98.92,
		amountKnown: false,
	};
	const claimedAverageAmount = {
		resolver: "expression",
		config: { expression: "amount" },
		inputs: {
			amount: {
				source: "provider" as const,
				provider: "claimed-average",
				arguments: { fallback: 303.06 },
			},
		},
	};

	it("derives the claimed-average kind and fallback from the stored descriptor", () => {
		const draft = draftFromTransaction(schedule, null, claimedAverageAmount);
		expect(draft.amountKind).toBe("claimed-average");
		expect(draft.claimedAverageFallback).toBe("303.06");
	});

	it("defaults to fixed with the current amount as the starting amount", () => {
		const draft = draftFromTransaction(schedule, null, {
			resolver: "expression",
			config: { expression: "98.92" },
			inputs: {},
		});
		expect(draft.amountKind).toBe("fixed");
		expect(draft.claimedAverageFallback).toBe("98.92");
	});

	it("shows the amount type control for a schedule", () => {
		const draft = draftFromTransaction(schedule, null, claimedAverageAmount);
		render(
			<MoreOptions
				savedTransaction={schedule}
				transactions={[schedule]}
				transactionsLoaded
				draft={draft}
				updateDraft={() => {}}
				locked={false}
				categoryReadOnly={false}
				occurrenceOptions={[]}
			/>,
		);
		expect(screen.getByRole("combobox", { name: /Amount type/ })).toBeTruthy();
		expect(screen.getByLabelText(/Starting amount/)).toBeTruthy();
		expect(screen.queryByLabelText(/Annual amount increase/)).toBeNull();
	});
});
