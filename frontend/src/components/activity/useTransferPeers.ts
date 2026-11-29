import { useMemo } from "react";
import type { TransferLink } from "../../api/generated/model/transferLink.ts";
import {
	destinationIdsOf,
	type Account,
	type Transaction,
} from "../../domain/model.ts";
import { useTransferLinks } from "../../state/analyses.ts";
import type { TransferPeerSummary } from "./TransferLinkSection.tsx";

export interface TransferListState {
	peersById: Map<string, TransferPeerSummary>;
	linkedIds: Set<string>;
	loaded: boolean;
}

export type TransactionTransferState =
	| { loaded: false }
	| { loaded: true; peer: TransferPeerSummary | null; linked: boolean };

/** Project one row from the owning list's batched transfer lookup. */
export function transactionTransferState(
	state: TransferListState,
	transactionId: string,
): TransactionTransferState {
	return state.loaded
		? {
				loaded: true,
				peer: state.peersById.get(transactionId) ?? null,
				linked: state.linkedIds.has(transactionId),
			}
		: { loaded: false };
}

function transferPeerSummary({
	transactionId,
	link,
	transactionsById,
	accountNames,
}: {
	transactionId: string;
	link: TransferLink;
	transactionsById: Map<string, Transaction>;
	accountNames: Map<string, string>;
}): TransferPeerSummary {
	const peerId = link.legA === transactionId ? link.legB : link.legA;
	const self = transactionsById.get(transactionId);
	const peer = transactionsById.get(peerId);
	const selfIds = new Set(
		[self?.fromId, ...(self ? destinationIdsOf(self) : [])].filter(
			(id): id is string => typeof id === "string",
		),
	);
	const peerIds = [
		...(peer ? destinationIdsOf(peer) : []),
		peer?.fromId,
	].filter((id): id is string => typeof id === "string");
	const accountId =
		peerIds.find((id) => !selfIds.has(id)) ?? peerIds[0] ?? null;
	return {
		peerId,
		peerName: peer?.name ?? null,
		accountName: accountId ? (accountNames.get(accountId) ?? null) : null,
	};
}

/** Resolve transfer display state once from the shared cached link query. */
export function useTransferPeers(
	transactions: Transaction[],
	accounts: Pick<Account, "id" | "name">[],
): TransferListState {
	const linksQuery = useTransferLinks();
	return useMemo(() => {
		const links = linksQuery.data?.links ?? [];
		const linksByTransactionId = new Map<string, TransferLink>();
		for (const link of links) {
			if (!linksByTransactionId.has(link.legA))
				linksByTransactionId.set(link.legA, link);
			if (!linksByTransactionId.has(link.legB))
				linksByTransactionId.set(link.legB, link);
		}
		const transactionsById = new Map(transactions.map((row) => [row.id, row]));
		const accountNames = new Map(
			accounts.map((account) => [account.id, account.name]),
		);
		const peersById = new Map<string, TransferPeerSummary>();
		const linkedIds = new Set<string>();
		for (const row of transactions) {
			const link = linksByTransactionId.get(row.id);
			if (!link) continue;
			linkedIds.add(row.id);
			peersById.set(
				row.id,
				transferPeerSummary({
					transactionId: row.id,
					link,
					transactionsById,
					accountNames,
				}),
			);
		}
		return {
			peersById,
			linkedIds,
			loaded: linksQuery.data !== undefined,
		};
	}, [linksQuery.data, transactions, accounts]);
}
