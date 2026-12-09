import { useId, useState } from "react";
import { EVALUATION_KINDS, type EvaluationInstance } from "@/api/contracts.ts";
import { useSaveForm } from "./useSaveForm.ts";
import {
	createEvaluation,
	updateEvaluation,
} from "@/api/generated/endpoints.ts";
import type { Evaluation } from "../../domain/model.ts";
import { parseUnion } from "../../domain/guards.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import {
	getEvaluationSummary,
	refreshEvaluations,
} from "../../state/workspaceResources.ts";
import { useSavedAccounts } from "../../state/savedState.ts";
import { parseDisplayNumber } from "./formValues.ts";
import { Input } from "@/components/ui/input.tsx";
import { EditorDialog } from "./EditorDialog.tsx";
import { EditorField, EditorSelect, MoneyField } from "./editorFields.tsx";

type EditableKind = "netWorthThreshold" | "accountBalance";

function initialKind(item: Evaluation | null): EditableKind {
	return item?.kind === "accountBalance"
		? "accountBalance"
		: "netWorthThreshold";
}

function initialTarget(item: Evaluation | null): number {
	return item &&
		(item.kind === "netWorthThreshold" || item.kind === "accountBalance")
		? (item.config.target ?? 1000000)
		: 1000000;
}

function initialAccountId(item: Evaluation | null): string {
	return item?.kind === "accountBalance" ? (item.config.accountId ?? "") : "";
}

/** Stored config for one evaluation, to preserve keys the form never edits. */
function storedConfig(instanceId: string): Record<string, unknown> {
	const summary = getEvaluationSummary();
	if (!summary) return {};
	const rows: EvaluationInstance[] = [];
	for (const kind of EVALUATION_KINDS) rows.push(...summary.evaluations[kind]);
	const row = rows.find((item) => item.instanceId === instanceId);
	return row ? { ...(row.config as Record<string, unknown>) } : {};
}

/** Row-first evaluation editor. Saves straight to the server; no draft involved. */
export function EvaluationEditor({
	item,
	onSaved,
	onClose,
}: {
	item: Evaluation | null;
	onSaved: () => void;
	onClose: () => void;
}) {
	const [name, setName] = useState(item?.name ?? "");
	const [kind, setKind] = useState<EditableKind>(initialKind(item));
	const [target, setTarget] = useState(String(initialTarget(item)));
	const [accountId, setAccountId] = useState(initialAccountId(item));
	const nameId = useId();
	const kindId = useId();
	const targetId = useId();
	const accountIdInput = useId();
	const savedAccounts = useSavedAccounts();
	const accounts = (savedAccounts ?? []).filter((account) => !account.archived);

	const dirty =
		name !== (item?.name ?? "") ||
		kind !== initialKind(item) ||
		target !== String(initialTarget(item)) ||
		accountId !== initialAccountId(item);

	const form = useSaveForm({
		validate: () => {
			if (!name.trim()) return "Give the evaluation a name.";
			const parsedTarget = parseDisplayNumber(target);
			if (parsedTarget === null || parsedTarget <= 0)
				return "Enter a target above zero.";
			if (kind === "accountBalance" && !accountId)
				return "Select an account for this account balance evaluation.";
			return null;
		},
		save: async () => {
			const values = {
				name: name.trim(),
				kind,
				target: parseDisplayNumber(target) ?? 0,
				accountId: kind === "accountBalance" ? accountId : null,
				enabled: item?.enabled ?? true,
			};
			const type = values.kind;
			const stored = item ? storedConfig(item.instanceId) : {};
			const config =
				values.kind === "accountBalance"
					? { ...stored, accountId: values.accountId, target: values.target }
					: { ...stored, target: values.target };
			return performSave({
				call: () =>
					item
						? updateEvaluation(item.instanceId, {
								instanceId: item.instanceId,
								name: values.name,
								enabled: values.enabled,
								type,
								config,
							})
						: createEvaluation({
								instanceId: crypto.randomUUID(),
								name: values.name,
								enabled: values.enabled,
								type,
								config,
							}),
				refresh: refreshEvaluations,
				failureMessage: "The evaluation could not be saved.",
				suppressToast: true,
			});
		},
		onSaved,
		failureMessage: "The evaluation could not be saved.",
	});
	const { error, saving, submit } = form;

	return (
		<EditorDialog
			title={`${item ? "Edit" : "Add"} evaluation`}
			onClose={onClose}
			dirty={dirty}
			busy={saving}
			error={error}
			submitLabel={item ? "Save evaluation" : "Add evaluation"}
			submitDisabled={!dirty}
			onSubmit={() => void submit()}
		>
			<fieldset
				disabled={saving}
				className="m-0 grid grid-cols-2 gap-5 border-0 p-0 max-sm:grid-cols-1"
			>
				<EditorField
					label="Evaluation name"
					htmlFor={nameId}
					className="col-span-full"
				>
					<Input
						id={nameId}
						required
						maxLength={100}
						value={name}
						onChange={(event) => setName(event.target.value)}
						placeholder="e.g. A comfortable cash cushion"
						disabled={saving}
					/>
				</EditorField>
				<EditorField label="Measure" htmlFor={kindId}>
					<EditorSelect
						id={kindId}
						value={kind}
						onValueChange={(next) => {
							const parsed = parseUnion(next, [
								"netWorthThreshold",
								"accountBalance",
							] as const);
							if (parsed) setKind(parsed);
						}}
						options={[
							{ value: "netWorthThreshold", label: "Net worth" },
							{ value: "accountBalance", label: "An account balance" },
						]}
						disabled={saving}
					/>
				</EditorField>
				<MoneyField
					id={targetId}
					label="Target"
					required
					min="1"
					max="10000000000"
					step="1"
					value={target}
					onChange={(event) => setTarget(event.target.value)}
					disabled={saving}
				/>
				{kind === "accountBalance" && (
					<EditorField
						label="Account"
						htmlFor={accountIdInput}
						className="col-span-full"
					>
						<EditorSelect
							id={accountIdInput}
							value={accountId}
							onValueChange={setAccountId}
							placeholder="Select an account"
							options={accounts.map((account) => ({
								value: account.id,
								label: account.name,
							}))}
							disabled={saving}
						/>
					</EditorField>
				)}
			</fieldset>
		</EditorDialog>
	);
}
