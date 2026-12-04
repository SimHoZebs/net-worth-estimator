import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import {
	deletePaymentTerms,
	savePaymentTerms,
	updateAccount,
} from "@/api/generated/endpoints.ts";
import type { Account } from "../../domain/model.ts";
import type { AccountKind } from "../../api/contracts.ts";
import { isLiability } from "../../domain/accountKinds.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { useInlineEditor } from "../editors/useInlineEditor.ts";
import { parseDisplayNumber } from "../editors/formValues.ts";
import { accountUpdateBody } from "../editors/accountFields.ts";
import {
	balancesOptions,
	getAccountBalances,
	getPaymentTermsForAccount,
	refreshAccounts,
	refreshPaymentTerms,
	usePaymentTerms,
} from "../../state/workspaceResources.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import { useBeforeUnload } from "../../state/useBeforeUnload.ts";
import {
	persistSyncedAccountKind,
	syncedKindError,
} from "../../state/accountKind.ts";

export type AccountEditField =
	| "name"
	| "balance"
	| "kind"
	| "enabled"
	| "protected"
	| "ceiling"
	| "display"
	| "minimum"
	| "minimumPercent"
	| "dueDay"
	| "closingDay"
	| "time";

// Optional minimum/due terms are separate from the authoritative closing day.
// Their empty inputs only prefill the form; terms are written only when a terms
// field is edited, and can be removed without touching the closing day.

function parseDay(raw: string): number | null {
	const value = parseDisplayNumber(raw);
	return value !== null && Number.isInteger(value) ? value : null;
}

/**
 * Fields a synced account keeps locked. Kind, display basis and a tracked
 * card's closing day are owner config. The name joins them only where the
 * owner may rename the account, never for grouped loans or shared workspaces.
 */
export function isSyncedFieldLocked(
	field: AccountEditField,
	nameEditable: boolean,
): boolean {
	if (field === "kind" || field === "display" || field === "closingDay")
		return false;
	return !(nameEditable && field === "name");
}

/**
 * The name a synced save writes and whether it differs from the stored name.
 * A blank edit reports as changed so submit rejects it with a validation
 * message instead of silently discarding it.
 */
export function syncedNameDraft(
	nameEditable: boolean,
	draftName: string,
	storedName: string,
): { name: string; changed: boolean } {
	if (!nameEditable) return { name: storedName, changed: false };
	const name = draftName.trim();
	return { name, changed: name !== storedName };
}

export function useAccountEdit(
	account: Account,
	readOnly: boolean,
	nameEditable = false,
) {
	// Own the terms read so the card rows prefill from the authoritative row.
	usePaymentTerms();
	const terms = getPaymentTermsForAccount(account.id);
	const source = {
		name: account.name,
		balance: String(account.balance),
		kind: account.kind,
		enabled: account.enabled,
		displayBasis: (account.displayBasis ??
			"available") as Account["displayBasis"],
		minBalance: String(account.minBalance),
		maxBalance: account.maxBalance === null ? "" : String(account.maxBalance),
		noCeiling: account.maxBalance === null,
		minimumFixed: terms ? String(terms.minimumFixed) : "",
		minimumPercent:
			terms?.minimumPercent === undefined || terms.minimumPercent === null
				? ""
				: String(terms.minimumPercent * 100),
		dueDay: terms ? String(terms.dueDay) : "",
		statementClosingDay:
			account.statementClosingDay == null
				? ""
				: String(account.statementClosingDay),
	};
	const [observedAt, setObservedAt] = useState<string | null>(null);
	const editor = useInlineEditor<typeof source>({
		key: account.id,
		source,
		conflictMessage:
			"This account changed during your edit. Discard your edits before applying new changes.",
		onClose: () => {},
		onUpdated: (_patch, field) => {
			if (field === "balance" && observedAt === null)
				setObservedAt(new Date().toISOString().slice(0, 19));
		},
		onReset: () => setObservedAt(null),
	});
	const {
		draft,
		activeField,
		setActiveField,
		formId,
		error,
		setError,
		saving,
		setSaving,
		confirmCancel,
		dismissConfirm,
	} = editor;
	const scope = getUserScope();
	const instant = observedAt === null ? NaN : Date.parse(`${observedAt}Z`);
	const balanceTime =
		observedAt !== null && Number.isFinite(instant)
			? new Date(instant).toISOString()
			: null;
	const balanceAtTimeQuery = useQuery({
		...balancesOptions(scope, balanceTime ?? undefined),
		enabled: balanceTime !== null,
		select: (result) => {
			const row = result.accounts.find((row) => row.id === account.id);
			if (!row) throw new Error("The account is no longer available.");
			return row.balance;
		},
	});
	const balanceAtTime = balanceAtTimeQuery.data;
	const balanceForDirty = parseDisplayNumber(draft.balance);
	const adjustmentPending =
		observedAt !== null &&
		(balanceForDirty === null ||
			balanceAtTime === undefined ||
			balanceAtTimeQuery.isFetching ||
			balanceAtTimeQuery.isPending ||
			balanceAtTimeQuery.isError);
	const moved =
		observedAt !== null &&
		balanceForDirty !== null &&
		balanceAtTime !== undefined &&
		balanceForDirty !== balanceAtTime;
	const dirty = editor.dirty || adjustmentPending || moved;
	useBeforeUnload(dirty || saving);
	const update: (
		patch: Partial<typeof source>,
		field: AccountEditField,
	) => void = (patch, field) => {
		if (saving || (readOnly && isSyncedFieldLocked(field, nameEditable)))
			return;
		editor.update(patch, field);
	};
	const reset = () => editor.reset();
	const clearTerms = async () => {
		if (saving || readOnly || getPaymentTermsForAccount(account.id) === null)
			return;
		setSaving(true);
		setError(null);
		const ok = await performSave({
			call: () => deletePaymentTerms(account.id),
			refresh: refreshPaymentTerms,
			failureMessage: "The payment terms could not be removed.",
			onRejected: setError,
		});
		setSaving(false);
		if (ok) editor.patch({ minimumFixed: "", minimumPercent: "", dueDay: "" });
	};
	const submit = async (event: FormEvent) => {
		event.preventDefault();
		if (saving) return;
		// Synced accounts lock bank-owned facts. Kind, display basis, a
		// tracked card's closing day and an owner-editable name are owner
		// config and ride along on save; the current bounds stay verbatim.
		if (readOnly) {
			const syncedName = syncedNameDraft(
				nameEditable,
				draft.name,
				account.name,
			);
			const kindChanged = draft.kind !== account.kind;
			const basisChanged =
				(draft.displayBasis ?? "available") !==
				(account.displayBasis ?? "available");
			const closingChanged =
				draft.kind === "credit_card" &&
				(draft.statementClosingDay ?? "") !==
					(account.statementClosingDay == null
						? ""
						: String(account.statementClosingDay));
			if (
				!kindChanged &&
				!basisChanged &&
				!closingChanged &&
				!syncedName.changed
			) {
				reset();
				return;
			}
			if (syncedName.changed && !syncedName.name) {
				setError("Give the account a name.");
				return;
			}
			const closingDay = closingChanged
				? parseDay(draft.statementClosingDay ?? "")
				: null;
			if (
				closingChanged &&
				closingDay !== null &&
				(closingDay < 1 || closingDay > 31)
			) {
				setError("Enter a statement closing day between 1 and 31.");
				return;
			}
			if (editor.conflictError()) return;
			// The bank owns the balance, so a kind that contradicts it is
			// reported plainly instead of written. Shared with the modal
			// synced-kind path so both refuse identically.
			const contradiction = syncedKindError(
				parseDisplayNumber(draft.balance),
				draft.kind,
			);
			if (contradiction) {
				setError(contradiction);
				return;
			}
			setSaving(true);
			setError(null);
			const ok = await persistSyncedAccountKind(
				{
					id: account.id,
					name: syncedName.name,
					enabled: account.enabled,
					color: account.color,
				},
				draft.kind,
				basisChanged ? draft.displayBasis : undefined,
				closingChanged ? (closingDay === null ? null : closingDay) : undefined,
			);
			setSaving(false);
			if (ok) reset();
			else {
				setError(
					"The account could not be saved. Review the workspace notice and try again.",
				);
			}
			return;
		}
		if (editor.conflictError()) return;
		const name = draft.name.trim();
		const balance = parseDisplayNumber(draft.balance);
		const minBalance = parseDisplayNumber(draft.minBalance);
		const maxBalance = draft.noCeiling
			? null
			: parseDisplayNumber(draft.maxBalance);
		if (!name) {
			setError("Give the account a name.");
			return;
		}
		if (balance === null) {
			setError("Enter a balance in USD.");
			return;
		}
		if (minBalance === null) {
			setError("Enter a protected balance in USD.");
			return;
		}
		if (!draft.noCeiling && maxBalance === null) {
			setError("Enter a maximum balance in USD or select No ceiling.");
			return;
		}
		if (maxBalance !== null && maxBalance < minBalance) {
			setError("The ceiling must be at least the protected balance.");
			return;
		}
		if (draft.kind === "debt" && balance > 0) {
			setError("Enter debt as a negative balance.");
			return;
		}
		// Only a credit card carries a closing day; an empty field means
		// unknown and clears it. A supplied day must be 1..31.
		const statementClosingDay =
			draft.kind === "credit_card"
				? parseDay(draft.statementClosingDay ?? "")
				: null;
		if (
			statementClosingDay !== null &&
			(statementClosingDay < 1 || statementClosingDay > 31)
		) {
			setError("Enter a statement closing day between 1 and 31.");
			return;
		}
		const termFields = ["minimumFixed", "minimumPercent", "dueDay"] as const;
		const termsDirty =
			isLiability(draft) &&
			termFields.some((field) => draft[field] !== source[field]);
		let cardTerms: {
			accountId: string;
			minimumFixed: number;
			minimumPercent?: number;
			dueDay: number;
		} | null = null;
		if (termsDirty) {
			const minimumFixed = parseDisplayNumber(draft.minimumFixed);
			const percent = draft.minimumPercent.trim()
				? parseDisplayNumber(draft.minimumPercent)
				: null;
			const dueDay = parseDay(draft.dueDay);
			if (minimumFixed === null || minimumFixed < 0) {
				setError("Enter a minimum payment in USD.");
				return;
			}
			if (
				draft.minimumPercent.trim() &&
				(percent === null || percent < 0 || percent > 100)
			) {
				setError("Enter the minimum percent as a number between 0 and 100.");
				return;
			}
			if (dueDay === null || dueDay < 1 || dueDay > 28) {
				setError("Enter a due day between 1 and 28.");
				return;
			}
			cardTerms = {
				accountId: account.id,
				minimumFixed,
				...(percent === null ? {} : { minimumPercent: percent / 100 }),
				dueDay,
			};
		}
		if (
			observedAt !== null &&
			(!Number.isFinite(instant) ||
				balanceAtTime === undefined ||
				balanceAtTimeQuery.isFetching ||
				balanceAtTimeQuery.isError)
		) {
			setError("Load the balance at the selected time before saving.");
			return;
		}
		if (!dirty) {
			reset();
			return;
		}
		setSaving(true);
		setError(null);
		const ok = await performSave({
			call: async () => {
				if (cardTerms) await savePaymentTerms(cardTerms);
				const row = getAccountBalances()?.accounts.find(
					(row) => row.id === account.id,
				);
				return updateAccount(account.id, {
					...accountUpdateBody({
						baseline: account,
						raw: row
							? ({
									id: row.id,
									name: row.name || row.id,
									kind: row.kind as AccountKind,
									minBalance: row.minBalance,
									maxBalance: row.maxBalance,
									color: row.color ?? null,
									enabled: row.enabled,
								} as Parameters<typeof accountUpdateBody>[0]["raw"])
							: undefined,
						values: {
							name,
							balance,
							kind: draft.kind,
							enabled: draft.enabled,
							displayBasis: draft.displayBasis,
							minBalance,
							maxBalance,
							noCeiling: draft.noCeiling,
							statementClosingDay,
						},
					}),
					...(moved ? { balance, observedAt: Math.floor(instant / 1000) } : {}),
				});
			},
			refresh: async () => {
				await refreshAccounts();
				if (cardTerms) await refreshPaymentTerms();
			},
			failureMessage: "The account could not be saved.",
			onRejected: setError,
		});
		setSaving(false);
		if (ok) reset();
	};
	return {
		draft: draft,
		activeField,
		formId,
		update,
		submit,
		reset,
		clearTerms,
		error,
		saving,
		dirty,
		confirmCancel,
		setConfirmCancel: editor.setConfirmCancel,
		observedAt,
		setObservedAt: (value: string) => {
			if (!readOnly && !saving) {
				setObservedAt(value);
				setActiveField("time");
				setError(null);
				dismissConfirm();
			}
		},
		balanceAtTime,
		balanceAtTimeQuery,
		saveBlocked:
			saving ||
			(observedAt !== null &&
				(!Number.isFinite(instant) ||
					balanceAtTime === undefined ||
					balanceAtTimeQuery.isFetching ||
					balanceAtTimeQuery.isPending ||
					balanceAtTimeQuery.isError)),
	};
}

export type AccountEdit = ReturnType<typeof useAccountEdit>;
