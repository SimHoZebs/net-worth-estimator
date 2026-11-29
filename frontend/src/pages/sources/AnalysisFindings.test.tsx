import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AnalysisFindings } from "./AnalysisFindings.tsx";

const mocks = vi.hoisted(() => ({
	feedError: false,
	feedPending: false,
	analysesError: false,
	analysisState: "ready",
	refetchFindings: vi.fn(),
	refetchAnalyses: vi.fn(),
}));

vi.mock("@/state/analysisFindingsFeed.ts", () => ({
	useAnalysisFindingsFeed: () => ({
		data: [],
		isError: mocks.feedError,
		isPending: mocks.feedPending,
		refetch: mocks.refetchFindings,
	}),
}));
vi.mock("@/state/analyses.ts", () => ({
	useAnalyses: () => ({
		data: { analyses: [{ type: "bnpl", state: mocks.analysisState }] },
		isError: mocks.analysesError,
		refetch: mocks.refetchAnalyses,
	}),
	useDismissAnalysisFinding: () => ({ mutate: vi.fn(), isPending: false }),
}));
vi.mock("@/state/workspaceResources.ts", () => ({
	useTransactionCatalog: () => ({ data: { items: [] } }),
}));
vi.mock("@/state/useUserScope.ts", () => ({ useUserReadOnly: () => false }));
vi.mock("@/components/analysis/PatternReview.tsx", () => ({
	PatternReview: () => null,
}));

beforeEach(() => {
	mocks.feedError = false;
	mocks.feedPending = false;
	mocks.analysesError = false;
	mocks.analysisState = "ready";
	mocks.refetchFindings.mockReset();
	mocks.refetchAnalyses.mockReset();
});

describe("AnalysisFindings failures", () => {
	it("renders the findings feed failure once with a scoped retry", async () => {
		const user = userEvent.setup();
		mocks.feedError = true;
		render(<AnalysisFindings />);

		expect(
			screen.getAllByText("Payment findings could not be loaded completely."),
		).toHaveLength(1);
		expect(
			screen.queryByText("Analysis results could not be loaded."),
		).toBeNull();
		await user.click(screen.getByRole("button", { name: "Retry findings" }));
		expect(mocks.refetchFindings).toHaveBeenCalledOnce();
	});

	it("keeps an analysis-status failure separate from feed retry", () => {
		mocks.analysisState = "failed";
		render(<AnalysisFindings />);

		expect(
			screen.getByText(
				"Analysis failed. Automatic retry pending. Account sync is unaffected.",
			),
		).toBeTruthy();
		expect(screen.queryByRole("button", { name: "Retry findings" })).toBeNull();
	});

	it("gives an analysis-status load failure its own retry", async () => {
		const user = userEvent.setup();
		mocks.analysesError = true;
		render(<AnalysisFindings />);

		expect(
			screen.getByText("Analysis status could not be loaded."),
		).toBeTruthy();
		await user.click(
			screen.getByRole("button", { name: "Retry analysis status" }),
		);
		expect(mocks.refetchAnalyses).toHaveBeenCalledOnce();
	});
});
