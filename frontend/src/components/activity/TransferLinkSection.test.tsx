import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const PEER_ID = "peer";
const PEER_NAME = "Coffee shop";

// A multi-destination peer: full destination list, not just the first.
const MULTI_DESTINATION_PEER = {
	id: PEER_ID,
	name: PEER_NAME,
	fromId: "checking",
	toId: "savings",
	destinations: ["savings", "vacation"],
};

const SELF = {
	id: "self",
	name: "Transfer out",
	fromId: "checking",
	toId: null,
	destinations: [] as string[],
};

const FINDING = {
	id: "f1",
	kind: "transfer",
	dismissed: false,
	transactionId: "self",
	evidence: [{ transactionIds: ["self", PEER_ID, "other"] }],
};

const state = vi.hoisted(() => ({ links: [] as unknown[] }));

vi.mock("../../state/analyses.ts", () => ({
	useAnalysisFindings: () => ({ data: { findings: [FINDING] } }),
	useConfirmTransferPair: () => ({
		isPending: false,
		isError: false,
		mutate: vi.fn(),
	}),
	useRemoveTransferLinkByLeg: () => ({
		isPending: false,
		isError: false,
		mutate: vi.fn(),
	}),
	useTransferLinks: () => ({ data: { links: state.links } }),
}));
vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => [
		{ id: "checking", name: "Checking" },
		{ id: "savings", name: "Savings" },
		{ id: "vacation", name: "Vacation" },
	],
	useSavedTransactions: () => [
		SELF,
		MULTI_DESTINATION_PEER,
		{ id: "other", name: "Other", fromId: "x", toId: null, destinations: [] },
	],
}));
vi.mock("../../state/useUserScope.ts", () => ({
	useUserReadOnly: () => false,
}));
vi.mock("../../state/notifications.ts", () => ({
	dismissKey: vi.fn(),
	notifyError: vi.fn(),
}));

const { TransferLinkSection } = await import("./TransferLinkSection.tsx");

describe("TransferLinkSection multi-destination peer", () => {
	it("picker label equals linked label for a multi-destination peer", () => {
		// Unlinked picker: read the actually rendered label from the DOM.
		state.links = [];
		const picker = render(<TransferLinkSection transactionId="self" />);
		const trigger = picker.container.querySelector(
			'#transfer-peer-f1, [role="combobox"]',
		) as HTMLElement;
		const pickerRendered = trigger?.textContent ?? "";
		// The picker renders `<label> · <account>`; the label is the peer name.
		const pickerLabel = pickerRendered.split("·")[0]?.trim() ?? "";
		expect(pickerRendered).not.toContain("Unknown");
		picker.unmount();

		// Linked view for the same peer: read the rendered linked label.
		state.links = [{ legA: "self", legB: PEER_ID }];
		const linked = render(<TransferLinkSection transactionId="self" />);
		const linkedLabel =
			linked.container.querySelector("strong + span")?.textContent?.trim() ??
			"";
		expect(linkedLabel).not.toContain("Unknown");

		// Picker label equals linked label for the multi-destination peer.
		expect(pickerLabel).toBe(linkedLabel);
	});
});
