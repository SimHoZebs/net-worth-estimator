import {
	AccountDisplayBasis as GeneratedAccountDisplayBasis,
	AccountKind as GeneratedAccountKind,
} from "./generated/model/index.ts";
import type { AccountBalanceRow } from "./generated/model/accountBalanceRow.ts";
import type { BackendPlannedPurchase } from "./contracts.ts";
import { NO_CEILING_SENTINEL, NO_FLOOR_SENTINEL } from "./contracts.ts";
import type { Account, PlannedPurchase } from "../domain/model.ts";

const ACCOUNT_KINDS = new Set<string>(Object.values(GeneratedAccountKind));

function accountKindOf(kind: Account["kind"]): Account["kind"] {
	if (!ACCOUNT_KINDS.has(kind))
		throw new Error(`Invalid account kind: ${JSON.stringify(kind)}`);
	return kind;
}

function displayBasisOf(
	basis: Account["displayBasis"] | undefined,
): Account["displayBasis"] {
	if (basis === undefined || basis === GeneratedAccountDisplayBasis.available)
		return GeneratedAccountDisplayBasis.available;
	if (basis === GeneratedAccountDisplayBasis.posted) return basis;
	throw new Error(`Invalid account display basis: ${JSON.stringify(basis)}`);
}

/** Canonical absent-bound translation for one balance row: backend
 * no-bound sentinels and a missing bound count as absent (null), and a
 * negative ceiling counts as absent too, matching display semantics.
 * Negative floors pass through untouched. Both display adaptation and the
 * kind-change write consume this one translator; the write omits absent
 * bounds instead of sending a sentinel or a negative ceiling. */
export function balanceRowBounds(row: {
	minBalance?: number | null;
	maxBalance?: number | null;
}): { minBalance: number | null; maxBalance: number | null } {
	const floor = row.minBalance;
	const ceiling = row.maxBalance;
	return {
		minBalance:
			floor === null || floor === undefined || floor === NO_FLOOR_SENTINEL
				? null
				: floor,
		maxBalance:
			ceiling === null ||
			ceiling === undefined ||
			ceiling === NO_CEILING_SENTINEL ||
			ceiling < 0
				? null
				: ceiling,
	};
}

/**
 * Saved balance row as a display account. The row query owns the data: the
 * modeled balance, balance-check presence, sync ownership, and archived state
 * all come from the server. Backend no-bound sentinels count as absent
 * before display, so a missing floor shows as zero and a missing ceiling as
 * unbounded. Negative floors pass through untouched: a debt account floored
 * below zero keeps its configured floor. The modeled amount stays the net-worth and projection authority;
 * availableBalance is the bank-reported current figure and stays null when
 * the bank reported none. When no available figure is reported the display
 * falls back to the posted figure, while the modeled amount remains the
 * net-worth authority. Current-balance surfaces read the account's display
 * basis (available by default, posted on owner choice), and a reported zero
 * is a real observation rather than missing evidence.
 */
export function balanceRowToDisplay(row: AccountBalanceRow): Account {
	const bounds = balanceRowBounds(row);
	return {
		display: row.display
			? { ...row.display, components: row.display.components ?? [] }
			: undefined,
		id: row.id,
		name: row.name || row.id,
		kind: accountKindOf(row.kind),
		enabled: row.enabled,
		archived: row.archived,
		balance: row.componentBalance ?? row.balance,
		minBalance: bounds.minBalance ?? 0,
		maxBalance: bounds.maxBalance,
		color: row.color ?? null,
		observedOn: row.observedOn,
		observedAt: row.observedAt ?? null,
		observedBalance: row.observedBalance ?? null,
		availableBalance: row.availableBalance ?? null,
		displayBasis: displayBasisOf(row.displayBasis),
		statementClosingDay: row.statementClosingDay ?? null,
		statementClosingDaySource: row.statementClosingDaySource ?? null,
		kindSource: row.kindSource ?? null,
		balanceCheck: row.hasCheckpoint,
		source: row.syncOwned
			? "Synced balance check"
			: row.hasCheckpoint
				? "Balance check"
				: "No balance check",
		readOnly: row.readOnly,
		syncOwned: row.syncOwned,
		...(row.institution ? { institution: row.institution } : {}),
		...(row.syncedName ? { syncedName: row.syncedName } : {}),
		...(row.currency ? { currency: row.currency } : {}),
		...(row.recognizedBusinessKey
			? { recognizedBusinessKey: row.recognizedBusinessKey }
			: {}),
		...(row.loanTerms ? { loanTerms: row.loanTerms } : {}),
	};
}

/**
 * Standalone planned-purchase row as a display purchase. The server remains
 * the authority on access when each row is saved through its dedicated API.
 */
export function plannedPurchaseRowToDisplay(
	row: BackendPlannedPurchase,
): PlannedPurchase {
	return {
		id: row.id,
		name: row.name || row.id,
		amount: Math.max(0, row.cost),
		fromId: row.fundingAccountId,
		startDate: row.earliestDate,
		enabled: row.enabled,
		readOnly: false,
		setAsidePerPaycheck: row.setAsidePerPaycheck,
	};
}
