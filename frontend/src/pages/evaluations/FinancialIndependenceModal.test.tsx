import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type {
	FinancialIndependenceAnalysis,
	FinancialIndependenceRange,
	IndependenceCandidate,
} from "../../domain/financialIndependence.ts";
import { independenceItem } from "../../mocks/financialIndependence.ts";
import { FinancialIndependenceModal } from "./FinancialIndependenceModal.tsx";

const overviewMock = vi.hoisted(() => vi.fn());
const evidenceMock = vi.hoisted(() => vi.fn());
const dataTableMock = vi.hoisted(() => vi.fn());
const configureMock = vi.hoisted(() => vi.fn());

vi.mock("./IndependenceOverview.tsx", () => ({
	IndependenceOverview: (props: {
		analysis: FinancialIndependenceAnalysis;
		range: FinancialIndependenceRange | null;
		candidate: IndependenceCandidate | undefined;
	}) => {
		overviewMock(props);
		return <div>Overview account: {props.analysis.accountNames.cash}</div>;
	},
}));
vi.mock("./IndependenceEvidence.tsx", () => ({
	IndependenceEvidence: (props: {
		analysis: FinancialIndependenceAnalysis;
		candidate: IndependenceCandidate;
	}) => {
		evidenceMock(props);
		return <div>Evidence date: {props.candidate.date}</div>;
	},
}));
vi.mock("./IndependenceDataTable.tsx", () => ({
	IndependenceDataTable: (props: {
		analysis: FinancialIndependenceAnalysis;
	}) => {
		dataTableMock(props);
		return <div>Funding rows: {props.analysis.candidates.length}</div>;
	},
}));
vi.mock("./IndependenceConfigure.tsx", () => ({
	IndependenceConfigure: ({ instanceId }: { instanceId: string }) => {
		configureMock({ instanceId });
		return <div>Configure target: {instanceId}</div>;
	},
}));

describe("FinancialIndependenceModal", () => {
	it("uses the evaluation item's nested analysis for every detail view", () => {
		const evaluation = independenceItem();
		const analysis = evaluation.financialIndependence!;
		const item = { ...evaluation, financialIndependence: analysis };
		const range: FinancialIndependenceRange = {
			probability: 0.8,
			date: "2036-02-01",
			dateProbability: 0.75,
			count: 20,
		};
		item.evaluation.name = "Early independence";
		analysis.accountNames.cash = "Nested cash account";
		analysis.diagnostics = [
			{
				code: "missing-financial-independence-source",
				message: "Funding source unavailable",
				severity: "warning",
				relatedAccountIds: ["cash"],
			},
		];
		const candidate =
			analysis.candidates.find((row) => row.date === analysis.defaultDate) ??
			analysis.candidates[0];

		render(
			<FinancialIndependenceModal
				item={item}
				range={range}
				onClose={vi.fn()}
			/>,
		);

		expect(
			screen.getByRole("heading", { name: "Early independence" }),
		).toBeTruthy();
		expect(
			screen.getByText("Overview account: Nested cash account"),
		).toBeTruthy();
		expect(screen.getByText(`Evidence date: ${candidate?.date}`)).toBeTruthy();
		expect(
			screen.getByText(`Funding rows: ${analysis.candidates.length}`),
		).toBeTruthy();
		expect(screen.getByText(/1 source or configuration issue/)).toBeTruthy();
		expect(screen.getAllByText(/Nested cash account/).length).toBeGreaterThan(
			1,
		);

		const overviewProps = overviewMock.mock.calls[0]![0] as {
			analysis: FinancialIndependenceAnalysis;
			range: FinancialIndependenceRange;
			candidate: IndependenceCandidate;
		};
		expect(overviewProps.analysis).toBe(analysis);
		expect(overviewProps.range).toBe(range);
		expect(overviewProps.candidate).toBe(candidate);
		expect(
			(
				evidenceMock.mock.calls[0]![0] as {
					analysis: FinancialIndependenceAnalysis;
				}
			).analysis,
		).toBe(analysis);
		expect(
			(
				dataTableMock.mock.calls[0]![0] as {
					analysis: FinancialIndependenceAnalysis;
				}
			).analysis,
		).toBe(analysis);

		fireEvent.click(screen.getByRole("tab", { name: "Configure" }));
		expect(configureMock).toHaveBeenCalledWith({
			instanceId: item.evaluation.instanceId,
		});
		expect(
			screen.getByText(`Configure target: ${item.evaluation.instanceId}`),
		).toBeTruthy();
	});
});
