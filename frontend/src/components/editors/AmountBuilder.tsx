import { useId, useMemo } from "react";
import type { ChangeEvent, ReactNode } from "react";
import {
	patchTemplateAmount,
	templateFieldsFromAmount,
} from "./amountDraft.ts";
import type {
	AmountTemplate,
	TransactionAmountResolution,
} from "../../api/contracts.ts";
import {
	amountRecipe,
	buildAmount,
	DEFAULT_BRACKETS_JSON,
	FALLBACK_TEMPLATES,
	plainLanguageForAmount,
	type AmountFieldDescriptor,
} from "../../domain/amountCatalog.ts";
import { isGroupedDisplay } from "../../domain/accountDisplay.ts";
import { isLiability } from "../../domain/accountKinds.ts";
import type { Account } from "../../domain/model.ts";
import { visibleAccounts } from "../../domain/model.ts";
import { useSavedAccounts } from "../../state/savedState.ts";
import {
	useSchedules,
	useTransactionCatalog,
} from "../../state/workspaceResources.ts";
import { useAmountTemplates } from "./amountTemplates.ts";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import {
	EditorField,
	EditorSelect,
	type EditorSelectOption,
} from "./editorFields.tsx";
import { Card, CardContent } from "@/components/ui/card.tsx";

type Option = { id: string; name: string; kind?: string };

const EMPTY_ACCOUNTS: Account[] = [];

export type AmountDraft = {
	templateId: string;
	fields: Record<string, string>;
};

function optionList(list: Option[]): EditorSelectOption[] {
	return list.map((item) => ({ value: item.id, label: item.name }));
}

/** Workspace accounts eligible for the selected amount recipe. */
export function amountAccountsForTemplate(
	templateId: string,
	accounts: Account[],
): Account[] {
	const assets =
		templateId === "account-percent" || templateId === "investment-growth";
	const debt = templateId === "owed-balance";
	return visibleAccounts(accounts).filter(
		(account) =>
			!isGroupedDisplay(account) &&
			(!(assets || debt) || isLiability(account) === debt),
	);
}

/** Resolve a controlled draft without giving the parent a second fields owner. */
export function resolveTemplateAmount(
	template: AmountTemplate,
	fields: Record<string, string>,
	accounts: Account[],
	initialAmount?: TransactionAmountResolution,
): TransactionAmountResolution {
	const source = initialAmount ?? template.amount ?? undefined;
	const currentFields = {
		...templateFieldsFromAmount(template.id, source),
		...fields,
	};
	const built = buildTemplateAmount(
		template.id,
		currentFields,
		amountAccountsForTemplate(template.id, accounts),
	);
	return source
		? patchTemplateAmount(template.id, source, built, fields)
		: built;
}

export function buildTemplateAmount(
	templateId: string,
	fields: Record<string, string>,
	accounts: { id: string }[],
): TransactionAmountResolution {
	const recipe = amountRecipe(templateId);
	const firstAccount = accounts[0]?.id ?? "checking";
	return recipe
		? buildAmount(recipe, fields, firstAccount)
		: buildAmount(
				amountRecipe("fixed")!,
				{ amount: fields.amount ?? "500" },
				firstAccount,
			);
}

function TemplateControl({
	label,
	inputKey,
	prefix,
	children,
}: {
	label: string;
	inputKey: string;
	prefix: string;
	children: (id: string) => ReactNode;
}) {
	const id = `${prefix}-${inputKey}`;
	return (
		<EditorField label={label} htmlFor={id}>
			{children(id)}
		</EditorField>
	);
}

function TemplateFields({
	templateId,
	accounts,
	transactions,
	schedules,
	fields,
	onField,
}: {
	templateId: string;
	accounts: Option[];
	transactions: Option[];
	schedules: Option[];
	fields: Record<string, string>;
	onField: (key: string, value: string) => void;
}) {
	const prefix = useId();
	const recipe = amountRecipe(templateId);
	if (!recipe) return null;
	const optionsFor = (field: AmountFieldDescriptor) => {
		switch (field.options) {
			case "accounts":
				return optionList(accounts);
			case "debtAccounts":
				return optionList(
					accounts.filter((account) => isLiability({ kind: account.kind })),
				);
			case "transactions":
				return optionList(transactions);
			case "schedules":
				return optionList(schedules);
			default:
				return [];
		}
	};
	return (
		<>
			{recipe.fields.map((field) => (
				<TemplateControl
					key={field.key}
					label={field.label}
					inputKey={field.key}
					prefix={prefix}
				>
					{(id) =>
						field.control === "select" ? (
							<EditorSelect
								id={id}
								emptyLabel={field.emptyLabel}
								options={optionsFor(field)}
								value={fields[field.key] ?? ""}
								onValueChange={(value) => onField(field.key, value)}
							/>
						) : field.control === "textarea" ? (
							<Textarea
								id={id}
								className={field.className}
								name={field.key}
								rows={4}
								value={fields[field.key] ?? DEFAULT_BRACKETS_JSON}
								onChange={(event: ChangeEvent<HTMLTextAreaElement>) =>
									onField(field.key, event.target.value)
								}
							/>
						) : (
							<Input
								id={id}
								name={field.key}
								type="number"
								step={field.step}
								placeholder={field.placeholder}
								value={fields[field.key] ?? ""}
								onChange={(event: ChangeEvent<HTMLInputElement>) =>
									onField(field.key, event.target.value)
								}
							/>
						)
					}
				</TemplateControl>
			))}
		</>
	);
}

export function AmountBuilder({
	draft,
	onDraftChange,
	hidePicker,
	fixedAmount,
	initialAmount,
	onCommit,
}: {
	draft: AmountDraft;
	onDraftChange: (draft: AmountDraft) => void;
	hidePicker?: boolean;
	fixedAmount?: TransactionAmountResolution;
	initialAmount?: TransactionAmountResolution;
	onCommit?: (amount: TransactionAmountResolution) => void;
}) {
	const queriedTemplates = useAmountTemplates();
	const list = queriedTemplates.length ? queriedTemplates : FALLBACK_TEMPLATES;
	const savedAccounts = useSavedAccounts();
	const schedulesQuery = useSchedules();
	const catalogQuery = useTransactionCatalog();
	const workspaceAccounts = savedAccounts ?? EMPTY_ACCOUNTS;
	const template =
		list.find((item) => item.id === draft.templateId) ?? list[0]!;
	const accounts = useMemo(
		() =>
			amountAccountsForTemplate(template.id, workspaceAccounts).map(
				(account) => ({
					id: account.id,
					name: account.name,
					kind: account.kind,
				}),
			),
		[template.id, workspaceAccounts],
	);
	const transactions = useMemo(
		() =>
			(catalogQuery.data?.items ?? []).map((item) => ({
				id: item.id,
				name: item.name,
			})),
		[catalogQuery.data],
	);
	const schedules = useMemo(
		() =>
			(schedulesQuery.data?.schedules ?? []).map((schedule) => ({
				id: schedule.id,
				name: schedule.name,
			})),
		[schedulesQuery.data],
	);
	const source = initialAmount ?? template.amount ?? undefined;
	const currentFields = useMemo(
		() => ({
			...templateFieldsFromAmount(template.id, source),
			...draft.fields,
		}),
		[draft.fields, source, template.id],
	);
	const amount = useMemo(
		() =>
			fixedAmount ??
			resolveTemplateAmount(
				template,
				draft.fields,
				workspaceAccounts,
				initialAmount,
			),
		[draft.fields, fixedAmount, initialAmount, template, workspaceAccounts],
	);
	const plain = plainLanguageForAmount(amount);
	const wire = JSON.stringify(amount, null, 2);
	const templatePickerId = useId();
	return (
		<Card size="sm" className="mt-3 mb-5">
			<CardContent className="flex flex-col gap-4">
				{!hidePicker && (
					<>
						<div className="grid grid-cols-2 gap-5 max-sm:grid-cols-1">
							<EditorField
								label="What kind of amount?"
								htmlFor={templatePickerId}
							>
								<EditorSelect
									id={templatePickerId}
									value={template.id}
									onValueChange={(next) =>
										onDraftChange({ templateId: next, fields: {} })
									}
									options={list.map((item) => ({
										value: item.id,
										label: item.label,
									}))}
								/>
							</EditorField>
						</div>
						<p className="text-muted-foreground">
							<strong>{template.label}.</strong> {template.summary}{" "}
							{template.whenToUse && (
								<span>Use when: {template.whenToUse}</span>
							)}
						</p>
					</>
				)}
				{!fixedAmount && (
					<>
						<div className="grid grid-cols-2 gap-5 max-sm:grid-cols-1">
							<TemplateFields
								templateId={template.id}
								accounts={accounts}
								transactions={transactions}
								schedules={schedules}
								fields={currentFields}
								onField={(key, value) =>
									onDraftChange({
										...draft,
										fields: { ...draft.fields, [key]: value },
									})
								}
							/>
						</div>
						{template.id === "schedule-percent" && schedulesQuery.isPending && (
							<p role="status">Loading schedules…</p>
						)}
						{template.id === "schedule-percent" && schedulesQuery.isError && (
							<RetryAlert
								message="Schedules could not be loaded."
								onRetry={() => void schedulesQuery.refetch()}
								retryVariant="outline"
								retrySize="sm"
							/>
						)}
					</>
				)}
				<p className="text-muted-foreground">{plain}</p>
				<details>
					<summary>Show saved data (JSON)</summary>
					<pre className="max-h-70 overflow-auto rounded-xl border border-border bg-muted p-3 text-xs whitespace-pre-wrap [word-break:break-word]">
						{wire}
					</pre>
				</details>
				{onCommit && (
					<div className="flex flex-wrap items-center justify-end gap-3">
						<Button type="button" onClick={() => onCommit(amount)}>
							Use this amount
						</Button>
					</div>
				)}
			</CardContent>
		</Card>
	);
}
