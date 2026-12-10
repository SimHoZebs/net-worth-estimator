import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { PatternToNewSchedulePreview } from "@/api/generated/model/patternToNewSchedulePreview.ts";
import { ApiHttpError } from "@/api/http.ts";
import { PatternReview } from "./PatternReview.tsx";

const mocks = vi.hoisted(() => ({
	previews: new Map<string, PatternToNewSchedulePreview>(),
	create: vi.fn(),
	invalidate: vi.fn(),
}));

vi.mock("@/state/analyses.ts", () => ({
	useDismissAnalysisFinding: () => ({
		mutate: vi.fn(),
		isPending: false,
		isError: false,
	}),
	useReviewAnalysisFinding: () => ({
		mutate: vi.fn(),
		isPending: false,
		isError: false,
	}),
	usePatternToNewSchedulePreviews: () => ({
		byFindingId: mocks.previews,
		isPending: false,
	}),
	usePatternToNewSchedulePreview: () => ({
		data: undefined,
		isPending: false,
		isError: false,
	}),
	useCreatePatternToNewSchedule: () => ({ mutate: vi.fn(), isPending: false }),
	usePatternToExistingSchedulePreview: () => ({
		data: undefined,
		isPending: false,
		isError: false,
	}),
	useAddPatternToExistingSchedule: () => ({
		mutate: vi.fn(),
		isPending: false,
	}),
	createPatternToNewScheduleForFinding: (...args: unknown[]) =>
		mocks.create(...args),
	invalidatePatternToNewScheduleQueries: (...args: unknown[]) =>
		mocks.invalidate(...args),
}));

vi.mock("@/state/savedState.ts", () => ({
	useSavedAccounts: () => [{ id: "checking", name: "Checking" }],
	useSavedTransactions: () => [],
}));

vi.mock("@/state/useUserScope.ts", () => ({
	useUserScope: () => ({
		status: "ready",
		key: "test",
		apiBaseUrl: "",
		resource: null,
		subject: null,
	}),
}));

vi.mock("@/state/serverQuery.ts", () => ({
	serverQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));

vi.mock("@/state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({ data: { items: [] } }),
}));

function recurringFinding(
	overrides: Partial<AnalysisFinding> = {},
): AnalysisFinding {
	return {
		id: "f1",
		analysisType: "recurring",
		analyzerVersion: "1",
		dismissed: false,
		evidence: [
			{ code: "recurring", reason: "", transactionIds: ["t1", "t2", "t3"] },
		],
		feedbackRevision: 0,
		firstDetectedAt: 0,
		inputRevision: 0,
		kind: "recurring",
		lastCheckedAt: 0,
		product: "monthly",
		provider: "ACME",
		role: "outflow",
		runId: "r",
		stale: false,
		status: "active",
		strength: "strong",
		transactionId: "t1",
		...overrides,
	};
}

function creatablePreview(
	findingId: string,
	name: string,
): PatternToNewSchedulePreview {
	return {
		findingId,
		patternKey: `recurring\x00monthly\x00${name}`,
		merchant: name,
		cadence: "monthly",
		accountId: "checking",
		creatable: true,
		currency: "USD",
		direction: "outflow",
		occurrences: [],
		upcoming: [],
		typicalAmount: "10.00",
		schedule: {
			name,
			amount: "10.00",
			recurrence: { unit: "month", interval: 1 },
			startDate: "2026-01-01",
			enabled: true,
			sourceAccountId: "checking",
		},
	};
}

beforeEach(() => {
	mocks.previews = new Map();
	mocks.create.mockReset();
	mocks.invalidate.mockReset();
	mocks.invalidate.mockResolvedValue(undefined);
	mocks.create.mockResolvedValue({
		value: { name: "Schedule" },
		saved: true,
		revision: "1",
		issues: [],
		patternKey: "",
	});
});

function renderReview(findings: AnalysisFinding[]) {
	return render(
		<PatternReview findings={findings} names={new Map()} readOnly={false} />,
	);
}

describe("PatternReview bulk schedule creation", () => {
	it("starts rows with established repetition unchecked and shows what would be created", async () => {
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		renderReview([recurringFinding()]);
		const checkbox = await screen.findByRole("checkbox", {
			name: "Create schedule for ACME",
		});
		expect(checkbox.getAttribute("aria-checked")).toBe("false");
		expect(
			screen.getByRole("button", { name: "Create 0 schedules" }),
		).toBeTruthy();
	});

	it("starts a confident payment purpose unchecked", async () => {
		mocks.previews.set("f1", creatablePreview("f1", "EMPLOYER"));
		renderReview([
			recurringFinding({
				kind: "income",
				product: "monthly",
				role: "inflow",
				pattern: { patternId: "p1", currency: "USD", typicalAmount: "1000.00" },
				evidence: [
					{ code: "income", reason: "", transactionIds: ["t1", "t2", "t3"] },
				],
			}),
		]);
		const checkbox = await screen.findByRole("checkbox", {
			name: /Create schedule for/i,
		});
		expect(checkbox.getAttribute("aria-checked")).toBe("false");
	});

	it("offers no checkbox for a non-creatable row", async () => {
		mocks.previews.set("f1", {
			...creatablePreview("f1", "ACME"),
			creatable: false,
		});
		renderReview([recurringFinding()]);
		await screen.findByText(/ACME/);
		expect(screen.queryByRole("checkbox")).toBeNull();
		expect(
			screen.queryByRole("button", { name: /Create 0 schedules/ }),
		).toBeTruthy();
	});
	it("lets the user check a creatable row", async () => {
		const user = userEvent.setup();
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		renderReview([recurringFinding()]);
		const checkbox = await screen.findByRole("checkbox", {
			name: "Create schedule for ACME",
		});
		await user.click(checkbox);
		expect(checkbox.getAttribute("aria-checked")).toBe("true");
		expect(
			screen.getByRole("button", { name: "Create 1 schedule" }),
		).toBeTruthy();
	});

	it("creates selected schedules sequentially, reports success, invalidates once", async () => {
		const user = userEvent.setup();
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		mocks.previews.set("f2", creatablePreview("f2", "BETA"));
		mocks.create.mockResolvedValue({
			value: { name: "X" },
			saved: true,
			revision: "1",
			issues: [],
			patternKey: "",
		});
		renderReview([
			recurringFinding({
				id: "f1",
				provider: "ACME",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["a1", "a2", "a3"] },
				],
				transactionId: "a1",
			}),
			recurringFinding({
				id: "f2",
				provider: "BETA",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["b1", "b2", "b3"] },
				],
				transactionId: "b1",
			}),
		]);
		for (const checkbox of await screen.findAllByRole("checkbox"))
			await user.click(checkbox);
		const action = await screen.findByRole("button", {
			name: "Create 2 schedules",
		});
		await user.click(action);
		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(2));
		expect(mocks.create.mock.calls[0]?.[1]).toBe("f1");
		expect(mocks.create.mock.calls[1]?.[1]).toBe("f2");
		expect(mocks.invalidate).toHaveBeenCalledTimes(1);
		expect((await screen.findAllByText(/Schedule created/)).length).toBe(2);
	});

	it("continues past a partial failure and does not stop the rest", async () => {
		const user = userEvent.setup();
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		mocks.previews.set("f2", creatablePreview("f2", "BETA"));
		mocks.create
			.mockRejectedValueOnce(new Error("boom"))
			.mockResolvedValueOnce({
				value: { name: "BETA" },
				saved: true,
				revision: "1",
				issues: [],
				patternKey: "",
			});
		renderReview([
			recurringFinding({
				id: "f1",
				provider: "ACME",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["a1", "a2", "a3"] },
				],
				transactionId: "a1",
			}),
			recurringFinding({
				id: "f2",
				provider: "BETA",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["b1", "b2", "b3"] },
				],
				transactionId: "b1",
			}),
		]);
		for (const checkbox of await screen.findAllByRole("checkbox"))
			await user.click(checkbox);
		await user.click(
			await screen.findByRole("button", { name: "Create 2 schedules" }),
		);
		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(2));
		expect(mocks.invalidate).toHaveBeenCalledTimes(1);
		expect(screen.getByText("boom")).toBeTruthy();
		expect(screen.getByText(/Schedule created/)).toBeTruthy();
	});

	it("finishes creating when invalidation rejects", async () => {
		const user = userEvent.setup();
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		mocks.create.mockResolvedValue({
			value: { name: "ACME" },
			saved: true,
			revision: "1",
			issues: [],
			patternKey: "",
		});
		mocks.invalidate.mockRejectedValue(new Error("invalidation failed"));
		renderReview([recurringFinding()]);
		await user.click(
			await screen.findByRole("checkbox", {
				name: "Create schedule for ACME",
			}),
		);
		const action = await screen.findByRole("button", {
			name: "Create 1 schedule",
		});
		await user.click(action).catch(() => undefined);
		// Creating finished (not stuck on "Creating…") and the created row's
		// selection was consumed, so the button drops back to zero.
		expect(
			await screen.findByRole("button", { name: "Create 0 schedules" }),
		).toBeTruthy();
		expect(mocks.invalidate).toHaveBeenCalledTimes(1);
	});
	it("shows 409 as already scheduled", async () => {
		const user = userEvent.setup();
		mocks.previews.set("f1", creatablePreview("f1", "ACME"));
		mocks.create.mockRejectedValueOnce(
			new ApiHttpError({ message: "conflict", status: 409 }),
		);
		renderReview([recurringFinding()]);
		await user.click(
			await screen.findByRole("checkbox", {
				name: "Create schedule for ACME",
			}),
		);
		await user.click(
			await screen.findByRole("button", { name: "Create 1 schedule" }),
		);
		await waitFor(() =>
			expect(screen.getByText("Already scheduled")).toBeTruthy(),
		);
		expect(mocks.invalidate).toHaveBeenCalledTimes(1);
	});
});

describe("multiple payment purposes on one row", () => {
	it("shows both badges and both Confirm/Not controls", async () => {
		const user = userEvent.setup();
		renderReview([
			recurringFinding({
				id: "income",
				kind: "income",
				product: "monthly",
				role: "inflow",
				pattern: {
					patternId: "p-income",
					currency: "USD",
					typicalAmount: "1000.00",
				},
				evidence: [{ code: "income", reason: "", transactionIds: ["t1"] }],
				transactionId: "t1",
				streamId: "stream-1",
			}),
			recurringFinding({
				id: "rent",
				kind: "rent",
				product: "monthly",
				role: "outflow",
				pattern: {
					patternId: "p-rent",
					currency: "USD",
					typicalAmount: "85.00",
				},
				evidence: [{ code: "rent", reason: "", transactionIds: ["t1"] }],
				transactionId: "t1",
				streamId: "stream-1",
			}),
		]);
		// row purpose badges
		expect(await screen.findByText("Income")).toBeTruthy();
		expect(screen.getByText("Rent")).toBeTruthy();
		// open dialog
		await user.click(await screen.findByRole("button", { name: /Review /i }));
		expect(
			screen.getByRole("button", { name: "Confirm income for ACME" }),
		).toBeTruthy();
		expect(
			screen.getByRole("button", { name: "Not income for ACME" }),
		).toBeTruthy();
		expect(
			screen.getByRole("button", { name: "Confirm rent for ACME" }),
		).toBeTruthy();
		expect(
			screen.getByRole("button", { name: "Not rent for ACME" }),
		).toBeTruthy();
	});
});

describe("multiple repetition patterns on one row", () => {
	it("renders one RepetitionActions (Not repeating) per repetition pattern", async () => {
		const user = userEvent.setup();
		renderReview([
			recurringFinding({
				id: "rep-1",
				provider: "ACME",
				streamId: "stream-2",
				product: "monthly",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["a1", "a2"] },
				],
				transactionId: "a1",
			}),
			recurringFinding({
				id: "rep-2",
				provider: "ACME",
				streamId: "stream-2",
				product: "weekly",
				evidence: [
					{ code: "recurring", reason: "", transactionIds: ["b1", "b2"] },
				],
				transactionId: "b1",
			}),
		]);
		await user.click(await screen.findByRole("button", { name: /Review /i }));
		expect(
			screen.getAllByRole("button", { name: /Reject repeating pattern for/ }),
		).toHaveLength(2);
		expect(screen.getAllByText("Not repeating")).toHaveLength(2);
	});
});
