import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Account } from "../../domain/model.ts";
import { AccountDetails } from "./AccountDetails.tsx";
import type { AccountEdit } from "./useAccountEdit.ts";

function account(overrides: Partial<Account> = {}): Account {
	return {
		id: "card-a",
		name: "Card A",
		kind: "credit_card",
		enabled: true,
		archived: false,
		balance: -18000,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-31",
		balanceCheck: true,
		source: "Manual entry",
		readOnly: false,
		observedAt: 1773133200,
		observedBalance: -18000,
		availableBalance: null,
		displayBasis: "available",
		statementClosingDay: 19,
		...overrides,
	};
}

function editStub(): AccountEdit {
	return {
		draft: {
			name: "Card A",
			kind: "credit_card",
			enabled: true,
			displayBasis: "available",
			minBalance: "0",
			maxBalance: "",
			noCeiling: true,
			minimumFixed: "25",
			minimumPercent: "2",
			dueDay: "10",
			statementClosingDay: "19",
		},
		formId: "details-form",
		activeField: null,
		update: vi.fn(),
		submit: vi.fn(),
		reset: vi.fn(),
		error: null,
		saving: false,
		dirty: false,
		confirmCancel: false,
		setConfirmCancel: vi.fn(),
		observedAt: null,
		setObservedAt: vi.fn(),
		balanceAtTime: undefined,
		balanceAtTimeQuery: {} as AccountEdit["balanceAtTimeQuery"],
		saveBlocked: false,
	} as unknown as AccountEdit;
}

describe("detected closing day hint", () => {
	it("names detection as the source when the server filled the day", () => {
		render(
			<AccountDetails
				account={account({ statementClosingDaySource: "detected" })}
				edit={editStub()}
				readOnly={false}
			/>,
		);
		const hint = screen.getByText("Detected from your card payments");
		expect(hint).toBeTruthy();
		const closing = screen.getByLabelText(
			/Statement closing day of the month/i,
		) as HTMLInputElement;
		expect(closing.getAttribute("aria-describedby")).toBe(
			"details-form-closing-hint",
		);
	});

	it("names automatic classification as the kind source", () => {
		render(
			<AccountDetails
				account={account({ kindSource: "system" })}
				edit={editStub()}
				readOnly={false}
			/>,
		);
		expect(
			screen.getByText("Set automatically when this account first synced"),
		).toBeTruthy();
	});

	it("stays silent about kind provenance for owner-chosen kinds", () => {
		render(
			<AccountDetails
				account={account({ kindSource: "owner" })}
				edit={editStub()}
				readOnly={false}
			/>,
		);
		expect(
			screen.queryByText("Set automatically when this account first synced"),
		).toBeNull();
	});

	it("stays silent for owner-set and unknown days", () => {
		const { rerender } = render(
			<AccountDetails
				account={account({ statementClosingDaySource: "owner" })}
				edit={editStub()}
				readOnly={false}
			/>,
		);
		expect(screen.queryByText("Detected from your card payments")).toBeNull();
		rerender(
			<AccountDetails
				account={account({ statementClosingDay: null })}
				edit={editStub()}
				readOnly={false}
			/>,
		);
		expect(screen.queryByText("Detected from your card payments")).toBeNull();
	});
});
