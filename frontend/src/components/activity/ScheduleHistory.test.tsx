import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { TransferLink } from "../../api/generated/model/transferLink.ts";
import type { Account, Transaction } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { ScheduleHistory } from "./ScheduleHistory.tsx";

const mocks = vi.hoisted(() => ({
	links: [] as TransferLink[],
	releaseOccurrence: vi.fn(),
	performSave: vi.fn(),
}));

vi.mock("../../state/analyses.ts", () => ({
	useTransferLinks: () => ({ data: { links: mocks.links } }),
}));
vi.mock("@/api/generated/endpoints.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/api/generated/endpoints.ts")>()),
	releaseOccurrence: mocks.releaseOccurrence,
}));
vi.mock("../../state/workspaceWrites.ts", () => ({
	performSave: mocks.performSave,
}));

const accounts: Account[] = [
	financialModelFixture.accounts[0]!,
	financialModelFixture.accounts[1]!,
];

function transaction(
	id: string,
	overrides: Partial<Transaction> = {},
): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id,
		name: id,
		kind: "transaction",
		fromId: "checking",
		toId: null,
		destinations: [],
		startDate: "2026-11-20",
		amount: 12,
		annualIncrease: 0,
		recognizedBusinessKey: "spotify",
		claimScheduleId: "schedule",
		...overrides,
	};
}

function renderHistory(
	allTransactions: Transaction[],
	options: { readOnly?: boolean } = {},
) {
	return render(
		<ScheduleHistory
			scheduleId="schedule"
			allTransactions={allTransactions}
			accounts={accounts}
			startDate="2026-11-01"
			onSelect={vi.fn()}
			readOnly={options.readOnly}
		/>,
	);
}

beforeEach(() => {
	mocks.links = [];
	mocks.releaseOccurrence.mockReset();
	mocks.releaseOccurrence.mockResolvedValue(undefined);
	mocks.performSave.mockReset();
	mocks.performSave.mockImplementation(async ({ call }) => {
		await call();
		return true;
	});
});

describe("schedule history transfer display", () => {
	it("resolves a linked peer from all saved transactions at the list boundary", () => {
		const visible = transaction("card-payment");
		const peer = transaction("bank-leg", {
			claimScheduleId: null,
			fromId: "savings",
		});
		mocks.links = [{ legA: visible.id, legB: peer.id } as TransferLink];
		const { container } = renderHistory([visible, peer]);

		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(screen.getByText("To Emergency fund")).toBeTruthy();
		expect(icon.querySelector("svg.lucide-arrow-right-left")).not.toBeNull();
		expect(icon.className).toContain("bg-accent");

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(screen.getByText("To Emergency fund")).toBeTruthy();
	});
});

describe("schedule history derived from the canonical list", () => {
	it("shows only claims for this schedule, newest first", () => {
		const older = transaction("older", { startDate: "2026-11-05" });
		const newer = transaction("newer", { startDate: "2026-11-20" });
		const unrelated = transaction("unrelated", { claimScheduleId: "other" });
		const rule = transaction("rule", {
			kind: "schedule",
			recognizedBusinessKey: undefined,
		});
		renderHistory([older, rule, unrelated, newer]);

		const region = screen.getByRole("region", {
			name: "Recorded transactions",
		});
		const names = within(region)
			.getAllByRole("row")
			.map((row) =>
				within(row)
					.getByRole("button", { name: /^View / })
					.getAttribute("aria-label"),
			);
		expect(names).toEqual([
			"View newer on Nov 20, 2026",
			"View older on Nov 5, 2026",
		]);
		expect(within(region).getByText("2")).toBeTruthy();
	});

	it("states when no transaction records an occurrence", () => {
		renderHistory([transaction("unrelated", { claimScheduleId: null })]);
		expect(
			screen.getByText(
				"No transactions record an occurrence of this schedule yet.",
			),
		).toBeTruthy();
	});

	it("offers direct release only where the owner may remove the occurrence", async () => {
		const editable = transaction("editable");
		const locked = transaction("locked", { readOnly: true });
		const pending = transaction("pending", {
			readOnly: true,
			pending: true,
			syncOwned: true,
		});
		renderHistory([editable, locked, pending]);

		expect(
			screen.getByRole("button", { name: "Remove editable from history" }),
		).toBeTruthy();
		expect(
			screen.getByRole("button", { name: "Remove pending from history" }),
		).toBeTruthy();
		expect(
			screen.queryByRole("button", { name: "Remove locked from history" }),
		).toBeNull();

		fireEvent.click(
			screen.getByRole("button", { name: "Remove editable from history" }),
		);
		expect(mocks.performSave).toHaveBeenCalledOnce();
		expect(mocks.releaseOccurrence).toHaveBeenCalledWith("editable");
		await waitFor(() =>
			expect(
				screen.getByRole("button", {
					name: "Remove editable from history",
				}),
			).toBeTruthy(),
		);
	});

	it("hides every release action in a read-only detail", () => {
		renderHistory([transaction("editable")], { readOnly: true });
		expect(
			screen.queryByRole("button", { name: "Remove editable from history" }),
		).toBeNull();
	});
});
