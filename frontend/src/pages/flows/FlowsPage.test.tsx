import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
	FLOW_NODE_ID_EXTERNAL,
	type FlowEdge,
	type FlowGraph,
} from "../../api/flows.ts";
import type { SankeyFlowInput } from "../../domain/flowDiagram.ts";
import type { FlowWindow } from "../../domain/flowWindow.ts";
import type { FlowFilterState } from "./FlowFilters.tsx";
import { FlowsPage } from "./FlowsPage.tsx";

interface FlowFiltersProps {
	window: FlowWindow;
	filters: FlowFilterState;
	onWindowChange: (window: FlowWindow) => void;
	onFiltersChange: (change: Partial<FlowFilterState>) => void;
}

interface FlowSankeyProps {
	input: SankeyFlowInput;
	selectedLaneId: string | null;
	onSelectLane: (laneId: string) => void;
}

const flowGraphMock = vi.hoisted(() => vi.fn());
const flowFiltersMock = vi.hoisted(() => vi.fn());
const flowSankeyMock = vi.hoisted(() => vi.fn());

vi.mock("../../state/useFlowGraph.ts", () => ({
	useFlowGraph: flowGraphMock,
}));
vi.mock("./FlowFilters.tsx", () => ({
	FlowFilters: (props: FlowFiltersProps) => {
		flowFiltersMock(props);
		return (
			<div>
				<button
					type="button"
					onClick={() =>
						props.onWindowChange({
							startDate: "2025-01-01",
							endDate: "2025-01-31",
						})
					}
				>
					Change dates
				</button>
				<button
					type="button"
					onClick={() => props.onFiltersChange({ accountId: "new-account" })}
				>
					Focus new account
				</button>
				<button
					type="button"
					onClick={() => props.onFiltersChange({ movement: "projected" })}
				>
					Planned only
				</button>
			</div>
		);
	},
}));
vi.mock("./FlowSankey.tsx", () => ({
	FlowSankey: (props: FlowSankeyProps) => {
		flowSankeyMock(props);
		return (
			<div>
				<p>Money-flow diagram</p>
				{props.input.lanes.map((lane) => (
					<button
						key={lane.laneId}
						type="button"
						onClick={() => props.onSelectLane(lane.laneId)}
					>
						Select flow {lane.laneId}
					</button>
				))}
				{props.selectedLaneId && <p>Selected lane {props.selectedLaneId}</p>}
			</div>
		);
	},
}));
vi.mock("./FlowEdgePanel.tsx", () => ({
	FlowEdgePanel: ({ item }: { item: { edge: FlowEdge } }) => (
		<div>Flow inspector for {item.edge.kind}</div>
	),
}));

function graph(): FlowGraph {
	return {
		startDate: "2026-01-01",
		endDate: "2026-01-31",
		nodes: [
			{
				id: "checking",
				name: "Checking",
				external: false,
				enabled: true,
				inflow: 100,
				outflow: 40,
			},
			{
				id: FLOW_NODE_ID_EXTERNAL,
				name: "External",
				external: true,
				enabled: true,
				inflow: 40,
				outflow: 100,
			},
			{
				id: "new-account",
				name: "New account",
				external: false,
				enabled: true,
				inflow: 0,
				outflow: 0,
			},
		],
		edges: [
			{
				from: "checking",
				to: FLOW_NODE_ID_EXTERNAL,
				kind: "outflow",
				movement: "actual",
				amount: 40,
				sources: [
					{
						transactionId: "tx-1",
						date: "2026-01-02",
						sequence: 0,
						requestedAmount: 40,
						realizedAmount: 40,
					},
				],
			},
		],
		unmatched: [
			{
				transactionId: "tx-2",
				date: "2026-01-03",
				sequence: 1,
				realizedAmount: 25,
			},
		],
		coverage: {
			observedAccounts: ["checking"],
			unobservedAccounts: ["new-account"],
		},
		totals: {
			actual: { inflow: 100, outflow: 40, transfer: 0 },
			projected: { inflow: 0, outflow: 0, transfer: 0 },
			unmatched: 25,
		},
		reconciliation: {
			windowEvents: 2,
			classifiedEvents: 1,
			unmatchedEvents: 1,
			eventsInflow: 100,
			eventsOutflow: 40,
			eventsTransfer: 0,
			edgesInflow: 100,
			edgesOutflow: 40,
			edgesTransfer: 0,
			reconciled: true,
		},
	};
}

beforeEach(() => {
	flowGraphMock.mockReset();
	flowFiltersMock.mockReset();
	flowSankeyMock.mockReset();
	flowGraphMock.mockReturnValue({
		data: graph(),
		isPending: false,
		isError: false,
		error: null,
		refetch: vi.fn(),
	});
});

describe("flows without balance corrections", () => {
	it("keeps unmatched and missing-starting-observation coverage without correction UI", () => {
		render(<FlowsPage />);
		expect(screen.getByText(/Partial coverage: 1 account has no/)).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Table" }));
		expect(
			screen.getByText(
				/\$25\.00 moved without a recorded path \(1 transaction\)/,
			),
		).toBeTruthy();
		expect(
			screen.getByText(/no starting balance observation: New account/),
		).toBeTruthy();
		expect(
			screen.queryByText(/correction|balance checks|unobserved money/i),
		).toBeNull();
	});
});

describe("flow filter contracts", () => {
	it("passes one SankeyFlowInput to the diagram", () => {
		render(<FlowsPage />);

		const props = flowSankeyMock.mock.calls.at(-1)![0] as FlowSankeyProps;
		expect(props.input.nodes.length).toBeGreaterThan(0);
		expect(props.input.lanes).toHaveLength(1);
		expect(props).not.toHaveProperty("nodes");
		expect(props).not.toHaveProperty("lanes");
	});

	it("keeps account and movement filters client-side with full-window totals", () => {
		render(<FlowsPage />);
		const window = flowGraphMock.mock.calls.at(-1)![0] as FlowWindow;

		fireEvent.click(screen.getByRole("button", { name: /^Select flow / }));
		expect(screen.getByText("Flow inspector for outflow")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "Focus new account" }));
		expect(screen.queryByText("Flow inspector for outflow")).toBeNull();
		expect(
			screen.getByText(/Flows involving New account: 0 of 1/),
		).toBeTruthy();
		expect(screen.getByText("$100.00")).toBeTruthy();
		expect(screen.getByText("$40.00")).toBeTruthy();
		expect(flowGraphMock.mock.calls.at(-1)![0]).toBe(window);

		fireEvent.click(screen.getByRole("button", { name: "Planned only" }));
		expect(screen.getByText("No money movement in this view")).toBeTruthy();
		expect(screen.getByText("$100.00")).toBeTruthy();
		expect(screen.getByText("$40.00")).toBeTruthy();
		expect(flowGraphMock.mock.calls.at(-1)![0]).toBe(window);
		expect(
			(flowFiltersMock.mock.calls.at(-1)![0] as FlowFiltersProps).filters,
		).toEqual({ accountId: "new-account", movement: "projected" });
	});

	it("changes the controlled date window and resets lane selection", () => {
		render(<FlowsPage />);
		fireEvent.click(screen.getByRole("button", { name: /^Select flow / }));
		expect(screen.getByText("Flow inspector for outflow")).toBeTruthy();

		fireEvent.click(screen.getByRole("button", { name: "Change dates" }));

		const nextWindow = {
			startDate: "2025-01-01",
			endDate: "2025-01-31",
		};
		expect(flowGraphMock.mock.calls.at(-1)![0]).toEqual(nextWindow);
		expect(
			(flowFiltersMock.mock.calls.at(-1)![0] as FlowFiltersProps).window,
		).toEqual(nextWindow);
		expect(
			(flowSankeyMock.mock.calls.at(-1)![0] as FlowSankeyProps).selectedLaneId,
		).toBeNull();
		expect(screen.queryByText("Flow inspector for outflow")).toBeNull();
	});
});
