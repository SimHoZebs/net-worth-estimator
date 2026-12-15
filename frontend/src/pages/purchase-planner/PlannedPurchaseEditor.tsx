import { useEffect, useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { PlannedPurchaseBody } from "@/api/generated/model/plannedPurchaseBody.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { previewSafeSpendingSummary } from "@/api/generated/endpoints.ts";
import { normalizeSafeSpendingSummary } from "@/api/contracts.ts";
import type { Account, PlannedPurchase } from "../../domain/model.ts";
import { visibleAccounts } from "../../domain/model.ts";
import { money, monthDay } from "../../domain/format.ts";
import { plannedPurchaseSchema } from "../../domain/modelSchemas.ts";
import { serverQueryClient } from "../../state/serverQuery.ts";
import { useSavedPurchases } from "../../state/savedState.ts";
import { getUserScope } from "../../auth/resourceScope.ts";
import { userResourceKey } from "../../state/scopedState.ts";
import { EditorDialog } from "../../components/editors/EditorDialog.tsx";
import { useSaveForm } from "../../components/editors/useSaveForm.ts";
import {
	saveNewPurchase,
	savePurchaseEdit,
} from "../../state/purchaseWrites.ts";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldLabel,
	FieldSet,
} from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Checkbox } from "@/components/ui/checkbox.tsx";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group.tsx";
import { parseDisplayNumber } from "../../components/editors/formValues.ts";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { blockedByName } from "./blockedBy.ts";
import {
	PurchaseStatus,
	purchasePlacementTone,
	purchaseStatusTone,
	type PurchaseStatusTone,
} from "./PurchaseStatus.tsx";
import type { PurchaseViewItem } from "./purchase.types.ts";
import { FUNDING_MODE_LABELS } from "./purchase.terms.ts";

type FundingMode = "buy" | "save";

const PREVIEW_DEBOUNCE_MS = 400;
export const PURCHASE_PREVIEW_PENDING = "Checking your paychecks…";

/** Amount per paycheck: 0 < amount <= cost. */
export function amountPerPaycheckValid(
	amountPerPaycheck: number | null,
	cost: number | null,
): boolean {
	if (amountPerPaycheck == null) return true; // buy-from-one-paycheck mode
	if (!Number.isFinite(amountPerPaycheck) || amountPerPaycheck <= 0)
		return false;
	if (cost == null || !Number.isFinite(cost) || cost <= 0) return false;
	return amountPerPaycheck <= cost;
}

/** Preview-only sentence and its tone for one placement. Placed and
 * saving keep their preview sentences; every other outcome returns no
 * sentence, because the editor renders PurchaseStatus for it instead of
 * deriving the same status line twice. The tone comes from the placement
 * through the same helper PurchaseStatus uses, never from the text. */
export function previewSentence(
	summary: SafeSpendingSummary,
	purchaseId: string,
	setAsidePerPaycheck: number | null,
): { text: string; tone: PurchaseStatusTone } {
	const paychecks = summary.paychecks;
	const placement = (summary.plannedPurchases ?? []).find(
		(entry) => entry.purchaseId === purchaseId,
	);
	const tone = purchasePlacementTone(placement ?? null);
	if (!placement) return { text: "", tone };
	const paycheck = placement.paycheckDate
		? paychecks.find((entry) => entry.date === placement.paycheckDate)
		: undefined;
	const left = paycheck?.left;
	if (placement.status === "placed") {
		return {
			text: `Lands on the ${placement.paycheckDate ? monthDay(placement.paycheckDate) : ""} paycheck and leaves ${
				left != null ? money(left) : "…"
			} for card spending.`,
			tone,
		};
	}
	if (placement.status === "saving") {
		const setAsides = paychecks.flatMap((entry) =>
			entry.purchases.filter(
				(draw) => draw.purchaseId === purchaseId && draw.kind === "set-aside",
			),
		);
		const total = setAsides.length;
		const amount =
			setAsidePerPaycheck ?? (total ? (setAsides[0]?.amount ?? 0) : 0);
		return {
			text: `Sets aside ${money(amount)} from ${total} ${
				total === 1 ? "paycheck" : "paychecks"
			}; covered by the ${
				placement.paycheckDate ? monthDay(placement.paycheckDate) : ""
			} paycheck, which then leaves ${left != null ? money(left) : "…"}.`,
			tone,
		};
	}
	return { text: "", tone };
}

export type PreviewCalloutState = "pending" | "error" | "ready";

/**
 * Prominent live-preview callout directly above the footer actions.
 * Pending and error keep the same footprint so the dialog does not jump.
 * The caller decides the state explicitly; this component never infers
 * pending or tone from the message text.
 */
function PreviewCallout({
	state,
	message,
	tone = "muted",
	enabled,
	statusNode,
}: {
	state: PreviewCalloutState;
	message?: string | null;
	tone?: PurchaseStatusTone;
	enabled: boolean;
	statusNode?: React.ReactNode;
}) {
	if (!enabled) return null;
	const pending = state === "pending";
	const error = state === "error";
	const toneClass = pending
		? "border-border bg-muted/50 text-muted-foreground"
		: error
			? "border-danger-border bg-danger-bg text-danger-text"
			: tone === "success"
				? "border-success-border bg-success-bg text-success-text"
				: tone === "warning"
					? "border-warning-border bg-warning-bg text-warning-text"
					: "border-border bg-muted/50 text-muted-foreground";
	return (
		<div
			role="status"
			aria-live="polite"
			aria-atomic="true"
			className={`min-h-[3.25rem] rounded-lg border px-3 py-2.5 text-sm ${toneClass}`}
			data-preview-state={state}
		>
			{pending ? (
				<span>{PURCHASE_PREVIEW_PENDING}</span>
			) : error ? (
				<span>{message ?? "Could not check your paychecks."}</span>
			) : message ? (
				<PreviewMessage text={message} />
			) : (
				statusNode
			)}
		</div>
	);
}

/** Emphasize paycheck date and amount-left within the callout. */
function PreviewMessage({ text }: { text: string }) {
	// Emphasize dollar amounts and paycheck dates; render the two-line variant.
	const lines = text.split("\n");
	return (
		<span className="flex flex-col gap-0.5">
			{lines.map((line, index) => (
				<span
					key={index}
					className={index === 0 ? "font-medium" : "text-xs opacity-80"}
				>
					{emphasize(line)}
				</span>
			))}
		</span>
	);
}

function emphasize(line: string): React.ReactNode {
	// Wrap "Dec 30 paycheck" and "$X" / "−$X" amounts in <strong>.
	const parts = line.split(
		/(\$[\d,]+(?:\.\d{2})?|−\$[\d,]+(?:\.\d{2})?|[A-Z][a-z]{2} \d{1,2} paycheck)/g,
	);
	return parts.map((part, index) => {
		if (
			/^−?\$[\d,]+(?:\.\d{2})?$/.test(part) ||
			/^[A-Z][a-z]{2} \d{1,2} paycheck$/.test(part)
		)
			return (
				<strong key={index} className="tabular-nums">
					{part}
				</strong>
			);
		return <span key={index}>{part}</span>;
	});
}

/**
 * Row-first planned-purchase editor. Saves one planned purchase straight to
 * the server; no draft persisted. A planned purchase is a hypothetical
 * draw on the paycheck ledger: it never posts money.
 */
export function PlannedPurchaseEditor({
	accounts,
	startDate,
	item,
	priority,
	onSaved,
	onClose,
}: {
	accounts: Account[];
	startDate: string;
	item: PlannedPurchase | null;
	/** Queue index of the row: the item index for edits, the end for adds. */
	priority: number;
	onSaved: () => void;
	onClose: () => void;
}) {
	const includeId = useId();
	const nameId = useId();
	const costId = useId();
	const accountId = useId();
	const earliestId = useId();
	const amountPerPaycheckId = useId();
	const fundingModeName = useId();
	const fundingModeLegendId = useId();
	const [previewId] = useState(() => crypto.randomUUID());
	// Funding accounts: enabled, non-archived; tracked cards fund purchases,
	// and anything outside Safe Spending reads as unplaced from the server.
	const fundable = visibleAccounts(accounts).filter(
		(account) => account.enabled,
	);
	const [name, setName] = useState(item?.name ?? "");
	const [amount, setAmount] = useState(item ? String(item.amount) : "");
	const [fromId, setFromId] = useState(item?.fromId ?? "");
	const [earliest, setEarliest] = useState(item?.startDate ?? startDate);
	const [enabled, setEnabled] = useState(item?.enabled ?? true);
	const [fundingMode, setFundingMode] = useState<FundingMode>(
		item?.setAsidePerPaycheck != null ? "save" : "buy",
	);
	const [amountPerPaycheck, setAmountPerPaycheck] = useState(
		item?.setAsidePerPaycheck != null ? String(item.setAsidePerPaycheck) : "",
	);

	const readOnly = item?.readOnly ?? false;
	const parsedCost = parseDisplayNumber(amount);
	const parsedPerPaycheck =
		fundingMode === "save" ? parseDisplayNumber(amountPerPaycheck) : null;
	const amountPerPaycheckOk = amountPerPaycheckValid(
		fundingMode === "save" ? parsedPerPaycheck : null,
		parsedCost,
	);
	const setAsidePerPaycheck: number | null =
		fundingMode === "save" ? parsedPerPaycheck : null;

	const dirty =
		name !== (item?.name ?? "") ||
		amount !== (item ? String(item.amount) : "") ||
		fromId !== (item?.fromId ?? "") ||
		earliest !== (item?.startDate ?? startDate) ||
		enabled !== (item?.enabled ?? true) ||
		setAsidePerPaycheck !== (item?.setAsidePerPaycheck ?? null);

	// ---- Live preview (debounced POST through react-query; keyed on draft) ----
	const draftPurchaseId = item?.id ?? previewId;
	const previewPurchase: PlannedPurchaseBody | null = (() => {
		if (readOnly) return null;
		if (!name.trim()) return null;
		if (parsedCost == null || !Number.isFinite(parsedCost) || parsedCost <= 0)
			return null;
		if (!fromId) return null;
		if (!earliest) return null;
		if (!amountPerPaycheckOk) return null;
		const purchase: PlannedPurchaseBody = {
			id: draftPurchaseId,
			name: name.trim(),
			cost: parsedCost,
			earliestDate: earliest,
			enabled,
			fundingAccountId: fromId,
			priority,
			...(setAsidePerPaycheck != null ? { setAsidePerPaycheck } : {}),
		};
		return purchase;
	})();

	const [debouncedPurchase, setDebouncedPurchase] =
		useState<PlannedPurchaseBody | null>(previewPurchase);
	useEffect(() => {
		const timer = setTimeout(() => {
			setDebouncedPurchase(previewPurchase);
		}, PREVIEW_DEBOUNCE_MS);
		return () => clearTimeout(timer);
	}, [previewPurchase]);

	const previewEnabled = debouncedPurchase != null && !readOnly;
	// `previewKey` is the serialized draft the visible result was computed for.
	const previewKey = JSON.stringify(debouncedPurchase ?? null);
	// Current draft (not yet debounced): a change means pending until re-served.
	const currentDraftKey = JSON.stringify(previewPurchase ?? null);
	const savedPurchases = useSavedPurchases();
	const nameById = new Map(
		(savedPurchases ?? []).map((purchase) => [purchase.id, purchase.name]),
	);

	const preview = useQuery(
		{
			queryKey: [
				...userResourceKey("safe-spending-summary", getUserScope()),
				"purchase-preview",
				previewKey,
			],
			queryFn: async ({ signal }) => {
				if (!debouncedPurchase) throw new Error("No preview draft.");
				return normalizeSafeSpendingSummary(
					(
						await previewSafeSpendingSummary(
							{ purchase: debouncedPurchase },
							{ signal },
						)
					).data,
				);
			},
			enabled: previewEnabled,
			staleTime: 0,
			gcTime: 0,
			retry: false,
			// Never show a stale preview as current.
			placeholderData: undefined,
		},
		serverQueryClient(),
	);

	// The preview state is decided here, explicitly: pending whenever the
	// current draft differs from the draft the visible result was computed
	// for, a fetch is in flight, or no result exists yet. A stale preview is
	// never shown as current. Error only counts for the current key.
	const previewBusy =
		preview.isPending || preview.isFetching || currentDraftKey !== previewKey;
	const previewState: PreviewCalloutState = previewBusy
		? "pending"
		: preview.isError
			? "error"
			: !preview.data
				? "pending"
				: "ready";
	const previewErrorMessage =
		previewState === "error"
			? preview.error instanceof Error
				? `Could not check your paychecks. ${preview.error.message}`
				: "Could not check your paychecks."
			: null;
	// Ready content is built only from the draft that produced this result:
	// the preview-only sentence for placed and saving placements, and the
	// shared PurchaseStatus row for every other outcome, so the editor and
	// the list row show the same placement wording and tone.
	const previewReady =
		previewState === "ready" && preview.data && debouncedPurchase
			? (() => {
					const summary = preview.data;
					const resultDraft = debouncedPurchase;
					const purchaseId = resultDraft.id ?? previewId;
					const sentence = previewSentence(
						summary,
						purchaseId,
						resultDraft.setAsidePerPaycheck ?? null,
					);
					const paychecks = summary.paychecks;
					const placement =
						(summary.plannedPurchases ?? []).find(
							(entry) => entry.purchaseId === purchaseId,
						) ?? null;
					const draftPurchase: PlannedPurchase = {
						id: purchaseId,
						name: resultDraft.name,
						amount: resultDraft.cost,
						fromId: resultDraft.fundingAccountId,
						startDate: resultDraft.earliestDate,
						enabled: resultDraft.enabled,
						readOnly: false,
						setAsidePerPaycheck: resultDraft.setAsidePerPaycheck ?? null,
					};
					const previewItem: PurchaseViewItem = {
						purchase: draftPurchase,
						priority: resultDraft.priority ?? priority,
						accountName:
							fundable.find(
								(account) => account.id === resultDraft.fundingAccountId,
							)?.name ?? "Funding account unavailable",
						placement,
						lastPaycheckDate: paychecks[paychecks.length - 1]?.date ?? null,
						blockerName: blockedByName(
							placement,
							summary.plannedPurchases ?? [],
							nameById,
						),
					};
					return {
						message: sentence.text || null,
						tone: purchaseStatusTone(previewItem),
						statusNode: sentence.text ? undefined : (
							<PurchaseStatus item={previewItem} paychecks={paychecks} />
						),
					};
				})()
			: null;

	// ---- Save ----
	const form = useSaveForm({
		validate: () => {
			if (!fromId) return "Choose a funding account.";
			if (!amountPerPaycheckOk)
				return "Amount per paycheck must be more than zero and no more than the cost.";
			const parsed = plannedPurchaseSchema.safeParse({
				id: item?.id ?? crypto.randomUUID(),
				name: name.trim(),
				amount: parseDisplayNumber(amount),
				fromId,
				startDate: earliest,
				enabled,
				readOnly: false,
				setAsidePerPaycheck,
			});
			if (!parsed.success)
				return (
					parsed.error.issues.map((issue) => issue.message).join(" ") ||
					"The purchase could not be saved. Review the form and try again."
				);
			return null;
		},
		save: async () => {
			const parsed = plannedPurchaseSchema.safeParse({
				id: item?.id ?? crypto.randomUUID(),
				name: name.trim(),
				amount: parseDisplayNumber(amount),
				fromId,
				startDate: earliest,
				enabled,
				readOnly: false,
				setAsidePerPaycheck,
			});
			if (!parsed.success) return false;
			const purchase: PlannedPurchase = parsed.data;
			// A failure reaches the toast from the purchase write; the form stays
			// open with its values for retry. Only validation stays inline.
			return item
				? savePurchaseEdit(purchase, priority)
				: saveNewPurchase(purchase, priority);
		},
		onSaved,
	});
	const { error, saving, submit } = form;

	return (
		<EditorDialog
			title={item ? "Edit purchase" : "Add purchase"}
			onClose={onClose}
			dirty={dirty}
			busy={saving}
			error={error}
			submitLabel={item ? "Save purchase" : "Add purchase"}
			submitDisabled={readOnly || saving || !dirty || !amountPerPaycheckOk}
			onSubmit={() => {
				if (!readOnly) void submit();
			}}
			preview={
				<PreviewCallout
					state={previewState}
					message={
						previewState === "error"
							? previewErrorMessage
							: previewReady?.message
					}
					tone={previewReady?.tone ?? "muted"}
					statusNode={previewReady?.statusNode}
					enabled={previewEnabled}
				/>
			}
		>
			{readOnly && (
				<Alert>
					<AlertDescription>
						These planned purchases are read-only.
					</AlertDescription>
				</Alert>
			)}
			<FieldSet
				disabled={readOnly || saving}
				className="grid grid-cols-2 gap-5 max-sm:gap-x-3 max-sm:gap-y-4 max-sm:grid-cols-1"
			>
				<Field className="col-span-full">
					<FieldLabel htmlFor={nameId}>Purchase name</FieldLabel>
					<Input
						id={nameId}
						required
						maxLength={100}
						value={name}
						onChange={(event) => setName(event.target.value)}
					/>
				</Field>
				<Field>
					<FieldLabel htmlFor={costId}>Cost (USD)</FieldLabel>
					<Input
						id={costId}
						type="number"
						inputMode="decimal"
						min="0.01"
						max="10000000000"
						step="0.01"
						required
						value={amount}
						onChange={(event) => setAmount(event.target.value)}
					/>
				</Field>
				<Field>
					<FieldLabel htmlFor={accountId}>Funding account</FieldLabel>
					<Select
						value={fromId}
						items={Object.fromEntries(
							fundable.map((account) => [account.id, account.name]),
						)}
						onValueChange={(value) => setFromId(value ?? "")}
					>
						<SelectTrigger id={accountId}>
							<SelectValue placeholder="Choose an account" />
						</SelectTrigger>
						<SelectContent>
							{fundable.map((account) => (
								<SelectItem key={account.id} value={account.id}>
									{account.name}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
				</Field>
				<Field className="col-span-full">
					<FieldLabel htmlFor={earliestId}>Earliest purchase date</FieldLabel>
					<Input
						id={earliestId}
						type="date"
						required
						value={earliest}
						onChange={(event) => setEarliest(event.target.value)}
					/>
				</Field>
				<fieldset className="col-span-full m-0 min-w-0 border-0 p-0">
					<legend id={fundingModeLegendId} className="mb-2 text-sm font-medium">
						Funding mode
					</legend>
					<RadioGroup
						value={fundingMode}
						onValueChange={(value) =>
							setFundingMode(value === "save" ? "save" : "buy")
						}
						aria-labelledby={fundingModeLegendId}
					>
						<Field orientation="horizontal">
							<RadioGroupItem value="buy" id={`${fundingModeName}-buy`} />
							<FieldContent>
								<FieldLabel htmlFor={`${fundingModeName}-buy`}>
									{FUNDING_MODE_LABELS.buyFromOnePaycheck}
								</FieldLabel>
							</FieldContent>
						</Field>
						<Field orientation="horizontal">
							<RadioGroupItem value="save" id={`${fundingModeName}-save`} />
							<FieldContent>
								<FieldLabel htmlFor={`${fundingModeName}-save`}>
									{FUNDING_MODE_LABELS.saveOverTime}
								</FieldLabel>
							</FieldContent>
						</Field>
					</RadioGroup>
				</fieldset>
				{fundingMode === "save" && (
					<Field className="col-span-full">
						<FieldLabel htmlFor={amountPerPaycheckId}>
							{FUNDING_MODE_LABELS.amountPerPaycheck}
						</FieldLabel>
						<Input
							id={amountPerPaycheckId}
							type="number"
							inputMode="decimal"
							min="0.01"
							max={parsedCost ?? undefined}
							step="0.01"
							required
							value={amountPerPaycheck}
							onChange={(event) => setAmountPerPaycheck(event.target.value)}
							aria-invalid={!amountPerPaycheckOk || undefined}
						/>
						{!amountPerPaycheckOk && (
							<FieldDescription>
								Amount per paycheck must be more than zero and no more than the
								cost.
							</FieldDescription>
						)}
					</Field>
				)}
				<Field orientation="horizontal" className="col-span-full">
					<Checkbox
						id={includeId}
						checked={enabled}
						disabled={readOnly || saving}
						onCheckedChange={(checked) => setEnabled(checked === true)}
					/>
					<FieldContent>
						<FieldLabel htmlFor={includeId}>
							Include in purchase queue
						</FieldLabel>
					</FieldContent>
				</Field>
			</FieldSet>
		</EditorDialog>
	);
}
