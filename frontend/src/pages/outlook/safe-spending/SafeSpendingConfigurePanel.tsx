import { useId } from "react";
import { AccountToggle } from "../../../components/AccountToggle.tsx";
import { FieldLegend, FieldSet } from "@/components/ui/field.tsx";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import type { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

/**
 * Configure view over the single draft owned by the detail sheet. The header
 * Save button submits this form through `formId`, so the draft stays in one
 * place across tab switches and discard handling. Only the owner's account
 * selections are editable; statement closing days are account settings.
 */
export function SafeSpendingConfigurePanel({
	formId,
	draft,
	disabled,
}: {
	formId: string;
	draft: ReturnType<typeof useSafeSpendingDraft>;
	disabled: boolean;
}) {
	const fieldId = useId();
	const {
		dirtyTrackedIds,
		dirtySpendingIds,
		saveFailed,
		save,
		selections: {
			cards,
			trackedIds,
			spendableAccounts,
			spendingIds,
			toggleAccount,
			toggleSpendingAccount,
		},
	} = draft;
	return (
		<form
			id={formId}
			aria-label="Evidence settings"
			className="grid content-start gap-3"
			onSubmit={(event) => {
				event.preventDefault();
				void save();
			}}
		>
			{saveFailed && (
				<p role="alert" className="m-0 text-sm text-danger-text">
					Changes were not saved. Review the values and try again.
				</p>
			)}
			<FieldSet>
				<FieldLegend id={`${fieldId}-cash`} variant="label">
					{labels.cashAccounts}
				</FieldLegend>
				<div className="flex flex-wrap gap-2">
					{spendableAccounts.map((account) => (
						<AccountToggle
							key={account.id}
							account={account}
							checked={spendingIds.includes(account.id)}
							disabled={disabled}
							dirty={dirtySpendingIds.has(account.id)}
							onToggle={() => toggleSpendingAccount(account.id)}
						/>
					))}
				</div>
			</FieldSet>
			<FieldSet>
				<FieldLegend variant="label">Tracked cards</FieldLegend>
				<div className="flex flex-wrap gap-2">
					{cards.map((account) => (
						<AccountToggle
							key={account.id}
							account={account}
							checked={trackedIds.includes(account.id)}
							disabled={disabled}
							dirty={dirtyTrackedIds.has(account.id)}
							onToggle={() => toggleAccount(account.id)}
						/>
					))}
				</div>
				<p className="m-0 text-sm leading-relaxed text-muted-foreground">
					Card statement closing days are set in account details.
				</p>
			</FieldSet>
		</form>
	);
}
