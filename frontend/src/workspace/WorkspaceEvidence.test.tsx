import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Account, Transaction } from "@/domain/model.ts";
import type { Projection } from "@/domain/result.ts";
import type { EvidenceTarget } from "../components/EvidenceDialog.tsx";
import { WorkspaceEvidence } from "./WorkspaceDialogs.tsx";

const mocks = vi.hoisted(() => ({
	projection: {
		base: null as Projection | Error | null,
		loading: true,
		baseError: null as string | null,
		retryProjection: vi.fn(),
	},
	accounts: null as Account[] | null,
	transactions: null as Transaction[] | null,
	startDate: null as string | null,
	position: {
		status: "error",
		data: null as { netWorth: number; asOfDate: string; accounts: [] } | null,
		retry: vi.fn(),
	},
	closeEvidence: vi.fn(),
}));

vi.mock("../state/useRemoteProjection.ts", () => ({
	DEFAULT_PROJECTION_YEARS: 30,
	useRemoteProjection: () => mocks.projection,
}));
vi.mock("../state/savedState.ts", () => ({
	useSavedAccounts: () => mocks.accounts,
	useSavedTransactions: () => mocks.transactions,
	useSavedStartDate: () => mocks.startDate,
}));
vi.mock("../state/useUserScope.ts", () => ({ useUserReadOnly: () => false }));
vi.mock("../state/useCurrentPosition.ts", () => ({
	useCurrentPosition: () => mocks.position,
}));
vi.mock("../components/evidence/ConstraintSnapshot.tsx", () => ({
	ConstraintSnapshot: () => null,
}));

function overlays(kind: EvidenceTarget["kind"]) {
	return {
		evidence: { kind },
		closeEvidence: mocks.closeEvidence,
	} as unknown as Parameters<typeof WorkspaceEvidence>[0]["overlays"];
}

beforeEach(() => {
	mocks.projection.base = null;
	mocks.projection.loading = true;
	mocks.projection.baseError = null;
	mocks.projection.retryProjection.mockReset();
	mocks.accounts = null;
	mocks.transactions = null;
	mocks.startDate = null;
	mocks.position.status = "error";
	mocks.position.data = null;
	mocks.position.retry.mockReset();
	mocks.closeEvidence.mockReset();
});

describe("WorkspaceEvidence dialog shell", () => {
	it("persists through lazy load, projection error, retry, saved-row load, and ready", async () => {
		const user = userEvent.setup();
		const view = render(<WorkspaceEvidence overlays={overlays("failure")} />);
		const shell = screen.getByRole("dialog", { name: "Underfunding evidence" });

		expect(shell.textContent).toContain("Loading evidence…");
		await screen.findByText("Loading projection…");
		expect(screen.getByRole("dialog")).toBe(shell);

		mocks.projection.loading = false;
		mocks.projection.base = new Error("Offline");
		mocks.projection.baseError = "Projection unavailable.";
		view.rerender(<WorkspaceEvidence overlays={overlays("failure")} />);
		expect(await screen.findByText("Projection unavailable.")).toBeTruthy();
		await user.click(screen.getByRole("button", { name: "Retry projection" }));
		expect(mocks.projection.retryProjection).toHaveBeenCalledOnce();
		expect(screen.getByRole("dialog")).toBe(shell);

		mocks.projection.base = { firstFailure: null } as Projection;
		view.rerender(<WorkspaceEvidence overlays={overlays("failure")} />);
		expect(await screen.findByText("Loading saved transactions…")).toBeTruthy();
		expect(screen.getByRole("dialog")).toBe(shell);

		mocks.accounts = [];
		mocks.transactions = [];
		mocks.startDate = "2026-11-01";
		view.rerender(<WorkspaceEvidence overlays={overlays("failure")} />);
		expect(
			await screen.findByText(
				"No underfunded transactions occur in this projection horizon.",
			),
		).toBeTruthy();
		expect(screen.getByRole("dialog")).toBe(shell);

		await user.keyboard("{Escape}");
		await waitFor(() => expect(mocks.closeEvidence).toHaveBeenCalledOnce());
	});

	it("persists the position shell through error, retry, and ready", async () => {
		const user = userEvent.setup();
		const view = render(<WorkspaceEvidence overlays={overlays("position")} />);
		const shell = screen.getByRole("dialog", {
			name: "The basis of your net worth",
		});

		expect(
			await screen.findByText("Could not load current position."),
		).toBeTruthy();
		await user.click(
			screen.getByRole("button", { name: "Retry current position" }),
		);
		expect(mocks.position.retry).toHaveBeenCalledOnce();
		expect(screen.getByRole("dialog")).toBe(shell);

		mocks.accounts = [];
		mocks.position.status = "ready";
		mocks.position.data = { netWorth: 0, asOfDate: "2026-11-29", accounts: [] };
		view.rerender(<WorkspaceEvidence overlays={overlays("position")} />);
		expect(await screen.findByText(/Assets minus debts/)).toBeTruthy();
		expect(screen.getByRole("dialog")).toBe(shell);
	});
});
