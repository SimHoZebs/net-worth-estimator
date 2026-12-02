import { describe, expect, it } from "vitest";
import { transferPeerAccountId, type Transaction } from "./model.ts";
import { resolveTransferPeer } from "../components/activity/TransferLinkSection.tsx";

type Leg = Pick<
	Transaction,
	"id" | "name" | "fromId" | "toId" | "destinations"
>;

function leg(overrides: Partial<Leg> & { id: string }): Leg {
	return {
		name: overrides.id,
		fromId: null,
		toId: null,
		destinations: [],
		...overrides,
	};
}

const accounts = [
	{ id: "checking", name: "Checking" },
	{ id: "savings", name: "Savings" },
];

function accountName(id: string | null): string | null {
	return accounts.find((account) => account.id === id)?.name ?? null;
}

describe("transferPeerAccountId", () => {
	it("prefers the peer destination the current leg does not share", () => {
		const self = leg({ id: "self", fromId: "checking", toId: "checking" });
		const peer = leg({
			id: "peer",
			fromId: "checking",
			toId: "checking",
			destinations: ["checking", "savings"],
		});
		expect(transferPeerAccountId({ self, peer })).toBe("savings");
	});

	it("falls back to the peer primary account when every account is shared", () => {
		const self = leg({ id: "self", fromId: "checking" });
		const peer = leg({ id: "peer", fromId: "checking", toId: "checking" });
		expect(transferPeerAccountId({ self, peer })).toBe("checking");
	});

	it("uses the single-destination draft when destinations are empty", () => {
		expect(
			transferPeerAccountId({
				self: leg({ id: "self", fromId: "checking" }),
				peer: leg({ id: "peer", toId: "savings" }),
			}),
		).toBe("savings");
	});

	it("stays null when the peer is unknown", () => {
		expect(
			transferPeerAccountId({
				self: leg({ id: "self", fromId: "checking" }),
				peer: undefined,
			}),
		).toBeNull();
	});
});

describe("transfer peer labels before and after linking", () => {
	it("names the same multi-destination account in the picker and the linked view", () => {
		const self = leg({ id: "out", name: "Transfer out", fromId: "checking" });
		const peer = leg({
			id: "in",
			name: "Transfer in",
			toId: "checking",
			destinations: ["checking", "savings"],
		});
		const transactions = [self, peer];
		const link = {
			legA: "out",
			legB: "in",
			findingId: "finding",
			actor: "owner",
			createdAt: 0,
		};

		// Picker composition from TransferLinkSection peerOptions.
		const pickerAccountId = transferPeerAccountId({ self, peer });
		const pickerLabel = `${peer.name}${pickerAccountId ? ` · ${accountName(pickerAccountId)}` : ""}`;

		// Linked view composition from resolveTransferPeer.
		const resolution = resolveTransferPeer({
			transactionId: "out",
			link,
			transactions,
			accounts,
		});
		const linkedLabel = `${resolution?.peerName}${resolution?.accountName ? ` · ${resolution.accountName}` : ""}`;

		expect(pickerAccountId).toBe("savings");
		expect(linkedLabel).toBe(pickerLabel);
	});
});
