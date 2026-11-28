import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { StatementAllocationRead } from "@/api/generated/model/statementAllocationRead.ts";
import { CardStatementsList } from "./CardStatementsList.tsx";

const { cardStatementsMock } = vi.hoisted(() => ({
	cardStatementsMock: vi.fn(),
}));

vi.mock("@/state/cardStatements.ts", () => ({
	useCardStatements: cardStatementsMock,
}));

type Query = {
	data?: StatementAllocationRead[];
	isPending: boolean;
	isError: boolean;
	refetch: () => void;
};

function query(
	data: StatementAllocationRead[] = [],
	overrides: Partial<Query> = {},
): Query {
	return {
		data,
		isPending: false,
		isError: false,
		refetch: vi.fn(),
		...overrides,
	};
}

function statement(
	overrides: Partial<StatementAllocationRead> = {},
): StatementAllocationRead {
	return {
		allocated: 0,
		allocations: null,
		remaining: 125.55,
		statement: {
			accountId: "card-a",
			balance: 125.55,
			closingDate: "2026-10-19",
			currency: "USD",
			dueDate: "2026-11-10",
			id: "stmt-oct",
			kind: "statement",
		},
		...overrides,
	};
}

beforeEach(() => {
	cardStatementsMock.mockReset();
});

describe("card statements list", () => {
	it("reads statements for its account and shows known dates and amounts", () => {
		cardStatementsMock.mockReturnValue(query([statement()]));
		render(<CardStatementsList accountId="card-a" />);
		expect(cardStatementsMock).toHaveBeenCalledWith("card-a");
		expect(
			screen.getByRole("region", { name: "Card statements" }),
		).toBeTruthy();
		expect(
			screen.queryByRole("heading", { name: "Card statements" }),
		).toBeNull();
		expect(screen.getByRole("table")).toBeTruthy();
		expect(screen.getByText("Card statement")).toBeTruthy();
		expect(screen.getAllByText("Oct 19, 2026")).toHaveLength(2);
		expect(screen.getByText("Due Nov 10, 2026 · $125.55 billed")).toBeTruthy();
		expect(screen.getByText("$125.55 remaining")).toBeTruthy();
		expect(screen.getByText("Open")).toBeTruthy();
		expect(screen.queryByRole("button")).toBeNull();
	});

	it("states unknown amounts, due date, and status explicitly", () => {
		cardStatementsMock.mockReturnValue(
			query([
				statement({
					remaining: 0,
					statement: {
						...statement().statement,
						balance: null,
						dueDate: null,
					},
				}),
			]),
		);
		render(<CardStatementsList accountId="card-a" />);
		expect(
			screen.getByText("Due date unknown · Billed amount unknown"),
		).toBeTruthy();
		expect(screen.getByText("Remaining unknown")).toBeTruthy();
		expect(screen.getByText("Status unknown")).toBeTruthy();
		expect(screen.queryByRole("button")).toBeNull();
	});

	it("keeps loading, empty, and error states distinct", () => {
		cardStatementsMock.mockReturnValue(query([], { isPending: true }));
		const { rerender } = render(<CardStatementsList accountId="card-a" />);
		expect(screen.getByText("Loading statements…")).toBeTruthy();
		expect(screen.queryByText("No recorded statements.")).toBeNull();
		cardStatementsMock.mockReturnValue(query());
		rerender(<CardStatementsList accountId="card-a" />);
		expect(screen.queryByText("Loading statements…")).toBeNull();
		expect(screen.getByText("No recorded statements.")).toBeTruthy();
		const retry = vi.fn();
		cardStatementsMock.mockReturnValue(
			query([], { isError: true, refetch: retry }),
		);
		rerender(<CardStatementsList accountId="card-a" />);
		expect(screen.queryByText("No recorded statements.")).toBeNull();
		fireEvent.click(screen.getByRole("button", { name: "Retry" }));
		expect(retry).toHaveBeenCalledOnce();
	});
});
