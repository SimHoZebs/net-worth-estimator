import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account } from "../../domain/model.ts";
import { AccountDetails } from "./AccountDetails.tsx";
import { LoanDetails } from "./LoanDetails.tsx";
import type { AccountEdit } from "./useAccountEdit.ts";

function account(overrides: Partial<Account> = {}): Account {
	return {
		id: "cash",
		name: "Cash",
		kind: "cash",
		enabled: true,
		archived: false,
		balance: 798.01,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-31",
		balanceCheck: true,
		source: "Synced balance check",
		readOnly: true,
		syncOwned: true,
		observedAt: 1773133200,
		observedBalance: 798.01,
		availableBalance: null,
		displayBasis: "available",
		...overrides,
	};
}

function editStub(
	displayBasis: "available" | "posted" = "available",
): AccountEdit {
	return {
		draft: {
			name: "Cash",
			kind: "cash",
			enabled: true,
			displayBasis,
			minBalance: "0",
			maxBalance: "",
			noCeiling: true,
			minimumFixed: "",
			minimumPercent: "",
			dueDay: "",
			statementClosingDay: "19",
		},
		formId: "form",
		saving: false,
		update: () => {},
	} as unknown as AccountEdit;
}

function renderDetails(kind: "account" | "loan") {
	const row = account({
		availableBalance: 1244.43,
		kind: kind === "loan" ? "debt" : "cash",
	});
	if (kind === "loan") {
		render(<LoanDetails account={row} readOnly={false} onEdit={() => {}} />);
		return;
	}
	render(<AccountDetails account={row} edit={editStub()} readOnly={false} />);
}

describe("details balance rows", () => {
	it.each(["account", "loan"] as const)("renders every %s balance", (kind) => {
		renderDetails(kind);
		const synced = screen.getByText("Jan 31, 2026");
		expect(synced.tagName).toBe("TIME");
		expect(synced.getAttribute("datetime")).toBe("2026-01-31");
	});
});
