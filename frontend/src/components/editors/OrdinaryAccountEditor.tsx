import { LockKeyhole } from "lucide-react";
import { useId, useState, type FormEvent } from "react";
import { createAccount, updateAccount } from "@/api/generated/endpoints.ts";
import type { Account } from "../../domain/model.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import { refreshAccounts } from "../../state/workspaceResources.ts";
import { parseDisplayNumber } from "./formValues.ts";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { FieldError } from "@/components/ui/field.tsx";
import { MoneyField } from "./editorFields.tsx";
import type { AccountDetailEditorProps } from "./AccountEditor.tsx";

function ordinaryDetailDirty(
	item: Account | null,
	balance: string,
	minBalance: string,
	maxBalance: string,
): boolean {
	return (
		balance !== String(item?.balance ?? 0) ||
		minBalance !== String(item?.minBalance ?? 0) ||
		maxBalance !==
			(item?.maxBalance === null || item?.maxBalance === undefined
				? ""
				: String(item.maxBalance))
	);
}

/** Row-first account editor. Saves straight to the server; no draft involved. */
export function OrdinaryAccountEditor({
	item,
	onSaved,
	formId,
	name,
	kind,
	enabled,
	detailState,
	onDetailStateChange,
}: AccountDetailEditorProps & { kind: Account["kind"] }) {
	const [balance, setBalance] = useState(String(item?.balance ?? 0));
	const [minBalance, setMinBalance] = useState(String(item?.minBalance ?? 0));
	const [maxBalance, setMaxBalance] = useState(
		item?.maxBalance === null || item?.maxBalance === undefined
			? ""
			: String(item.maxBalance),
	);
	const [error, setError] = useState<string | null>(null);
	const balanceId = useId();
	const minBalanceId = useId();
	const maxBalanceId = useId();

	const readOnly = item?.readOnly ?? false;
	const locked = readOnly || detailState.saving;
	const reportDirty = (
		nextBalance: string,
		nextMinBalance: string,
		nextMaxBalance: string,
	) => {
		onDetailStateChange({
			...detailState,
			dirty: ordinaryDetailDirty(
				item,
				nextBalance,
				nextMinBalance,
				nextMaxBalance,
			),
		});
	};

	const submit = async (event: FormEvent) => {
		event.preventDefault();
		if (readOnly || detailState.saving) return;
		const trimmedName = name.trim();
		if (!trimmedName) {
			setError("Give the account a name.");
			return;
		}
		const parsedBalance = parseDisplayNumber(balance) ?? 0;
		if (kind === "debt" && parsedBalance > 0) {
			setError("Enter debt as a negative balance.");
			return;
		}
		onDetailStateChange({ ...detailState, saving: true });
		setError(null);
		const body = {
			name: trimmedName,
			kind,
			enabled,
			displayBasis: item?.displayBasis ?? "available",
			minBalance: parseDisplayNumber(minBalance) ?? 0,
			...(maxBalance.trim() && parseDisplayNumber(maxBalance) !== null
				? { maxBalance: parseDisplayNumber(maxBalance) as number }
				: {}),
			...(item?.color ? { color: item.color } : {}),
		};
		const nowInstant = Math.floor(Date.now() / 1000);
		const moved =
			!item ||
			parsedBalance !== item.balance ||
			item.observedAt == null ||
			!item.balanceCheck;
		const ok = item
			? await performSave({
					call: () =>
						updateAccount(item.id, {
							...body,
							...(moved
								? {
										balance: parsedBalance,
										observedAt: nowInstant,
									}
								: {}),
						}),
					refresh: refreshAccounts,
					failureMessage: "The account could not be saved.",
				})
			: await performSave({
					call: () =>
						createAccount({
							...body,
							balance: parsedBalance,
							observedAt: nowInstant,
						}),
					refresh: refreshAccounts,
					failureMessage: "The account could not be saved.",
				});
		onDetailStateChange({ ...detailState, saving: false });
		if (ok) onSaved();
		else
			setError(
				"The account could not be saved. Review the workspace notice and try again.",
			);
	};

	return (
		<>
			{readOnly && (
				<Alert>
					<LockKeyhole aria-hidden="true" />
					<AlertDescription>
						Bank-synced accounts cannot be edited here.
					</AlertDescription>
				</Alert>
			)}
			<form
				id={formId}
				className="flex flex-col gap-4"
				onSubmit={(event) => void submit(event)}
			>
				<fieldset
					disabled={locked}
					className="m-0 grid grid-cols-2 gap-5 border-0 p-0 max-sm:grid-cols-1"
				>
					<MoneyField
						id={balanceId}
						label="Balance"
						required
						min="-10000000000"
						max="10000000000"
						step="0.01"
						value={balance}
						onChange={(event) => {
							const next = event.target.value;
							setBalance(next);
							reportDirty(next, minBalance, maxBalance);
						}}
						disabled={locked}
					/>
					<MoneyField
						id={minBalanceId}
						label="Protected balance"
						required
						min="0"
						max="10000000000"
						step="0.01"
						value={minBalance}
						onChange={(event) => {
							const next = event.target.value;
							setMinBalance(next);
							reportDirty(balance, next, maxBalance);
						}}
						disabled={locked}
					/>
					<MoneyField
						id={maxBalanceId}
						label="Maximum balance"
						min="0"
						max="10000000000"
						step="0.01"
						value={maxBalance}
						onChange={(event) => {
							const next = event.target.value;
							setMaxBalance(next);
							reportDirty(balance, minBalance, next);
						}}
						placeholder="No ceiling"
						disabled={locked}
					/>
				</fieldset>
				{error ? <FieldError>{error}</FieldError> : null}
			</form>
		</>
	);
}
