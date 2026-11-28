import { useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import type { ReceiptOutputBody } from "@/api/generated/model/index.ts";
import {
	receiptDetails,
	receiptDraft,
	type ReceiptDraft,
} from "@/domain/receipt.ts";
import { useReceipt, useReceiptActions } from "@/state/receipts.ts";
import { notifySuccess } from "../../state/notifications.ts";
import { DiscardConfirm, useDiscardGuard } from "../editors/EditorDialog.tsx";
import { useSaveForm } from "../editors/useSaveForm.ts";
import { Button } from "@/components/ui/button.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import {
	Field,
	FieldLabel,
	FieldLegend,
	FieldSet,
} from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import {
	Dialog,
	DialogContent,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";
import { cn } from "@/lib/utils.ts";
import { ReceiptItems } from "./ReceiptItems.tsx";
import { ReceiptPreview } from "./ReceiptPreview.tsx";
import { ReceiptExtractionEvidence } from "./ReceiptExtractionEvidence.tsx";
import {
	ReceiptExtractionAction,
	type ReceiptExtractionStatus,
} from "./ReceiptExtractionAction.tsx";
import {
	ReceiptImageActions,
	type ReceiptImageMutationState,
} from "./ReceiptImageActions.tsx";

function ReceiptField({
	id,
	label,
	className,
	children,
}: {
	id: string;
	label: string;
	className?: string;
	children: (id: string) => ReactNode;
}) {
	return (
		<Field className={cn("flex min-w-0 flex-col gap-2", className)}>
			<FieldLabel htmlFor={id}>{label}</FieldLabel>
			{children(id)}
		</Field>
	);
}

export function ReceiptReviewDialog({
	id,
	readOnly,
	extractionAvailable,
	onClose,
}: {
	id: string;
	readOnly: boolean;
	extractionAvailable: boolean;
	onClose: () => void;
}) {
	const query = useReceipt(id);
	if (query.data) {
		return (
			<ReceiptEditor
				payload={query.data}
				readOnly={readOnly}
				extractionAvailable={extractionAvailable}
				onClose={onClose}
				reload={() => void query.refetch()}
			/>
		);
	}
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
				<DialogHeader>
					<DialogTitle>Receipt details</DialogTitle>
				</DialogHeader>
				{query.error ? (
					<Alert variant="destructive">
						<AlertDescription className="min-w-0 break-words">
							<p className="my-1 whitespace-pre-line">{query.error.message}</p>
							<Button
								variant="link"
								className="mt-2 px-0 py-0.5 text-xs font-semibold"
								onClick={() => void query.refetch()}
							>
								Retry receipt
							</Button>
						</AlertDescription>
					</Alert>
				) : (
					<p role="status" className="text-sm text-muted-foreground">
						Loading private receipt…
					</p>
				)}
			</DialogContent>
		</Dialog>
	);
}

function ReceiptEditor({
	payload,
	readOnly,
	extractionAvailable,
	onClose,
	reload,
}: {
	payload: ReceiptOutputBody;
	readOnly: boolean;
	extractionAvailable: boolean;
	onClose: () => void;
	reload: () => void;
}) {
	const receipt = payload.receipt;
	const actions = useReceiptActions(receipt.transactionId);
	const [edit, setEdit] = useState<{
		revision: number;
		draft: ReceiptDraft;
	} | null>(null);
	const source = receiptDraft(
		receipt.draft ?? receipt.confirmed ?? receipt.extraction?.details,
	);
	const draft = edit?.draft ?? source;
	const dirty = JSON.stringify(draft) !== JSON.stringify(source);
	const conflict = dirty && edit?.revision !== receipt.revision;
	const busy =
		actions.extract.isPending ||
		actions.review.isPending ||
		actions.remove.isPending ||
		actions.replace.isPending;
	const extracting = receipt.status === "extracting";
	const imageMutation: ReceiptImageMutationState = actions.replace.isPending
		? "replace"
		: actions.remove.isPending
			? "delete"
			: actions.extract.isPending || actions.review.isPending
				? "other"
				: "idle";
	const extractionStatus: ReceiptExtractionStatus =
		actions.extract.isPending || extracting
			? "extracting"
			: !extractionAvailable
				? "unavailable"
				: receipt.status === "ready" && receipt.extraction
					? "complete"
					: "ready";
	const fieldPrefix = useId();
	const guard = useDiscardGuard({ dirty, busy });
	const update = (patch: Partial<ReceiptDraft>) => {
		setEdit({
			revision: edit?.revision ?? receipt.revision,
			draft: { ...draft, ...patch },
		});
		setError(null);
	};
	const lastSaveEvent = useRef<FormEvent<HTMLFormElement> | undefined>(undefined);
	const form = useSaveForm({
		initial: receiptDraft(
			receipt.draft ?? receipt.confirmed ?? receipt.extraction?.details,
		),
		validate: () => null,
		save: async () => {
			const submitter = (lastSaveEvent.current?.nativeEvent as SubmitEvent | undefined)
				?.submitter;
			const confirm =
				submitter instanceof HTMLButtonElement && submitter.value === "confirm";
			try {
				await actions.review.mutateAsync({
					id: receipt.id,
					revision: receipt.revision,
					details: receiptDetails(draft),
					confirm,
				});
				setEdit(null);
				guard.dismissConfirm();
				notifySuccess("receipt-notice", "Receipt details saved.");
				return true;
			} catch (cause) {
				return {
					ok: false,
					error:
						cause instanceof Error
							? cause.message
							: "The receipt could not be saved.",
				};
			}
		},
		onSaved: () => {},
	});
	const { error, setError, submit } = form;
	const save = (event: FormEvent<HTMLFormElement>) => {
		event.preventDefault();
		if (conflict || readOnly || busy) return;
		lastSaveEvent.current = event;
		void submit();
	};

	const mutationError = error ?? actions.extract.error?.message;
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) guard.requestClose(onClose);
			}}
		>
			<DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
				<DialogHeader>
					<DialogTitle>Receipt details</DialogTitle>
				</DialogHeader>
				{receipt.problem && (
					<Alert
						variant="default"
						role="status"
						className={cn(
							"border-warning-border bg-warning-bg text-warning-text",
						)}
					>
						<AlertDescription className="text-warning-text">
							<p>{receipt.problem.message}</p>
						</AlertDescription>
					</Alert>
				)}
				{readOnly && extracting && (
					<p role="status" className="text-sm text-muted-foreground">
						Extracting receipt. Updates appear when complete.
					</p>
				)}
				{receipt.status === "interrupted" && (
					<Alert
						variant="default"
						role="status"
						className={cn(
							"border-warning-border bg-warning-bg text-warning-text",
						)}
					>
						<AlertDescription className="text-warning-text">
							<p>
								The previous extraction was interrupted. Retry extraction or
								enter the details manually.
							</p>
						</AlertDescription>
					</Alert>
				)}
				{(conflict || mutationError) && (
					<Alert variant="destructive">
						<AlertDescription className="min-w-0 break-words">
							<p className="my-1 whitespace-pre-line">
								{conflict
									? "This receipt changed during your edit."
									: mutationError}
							</p>
							<Button
								variant="link"
								className="mt-2 px-0 py-0.5 text-xs font-semibold"
								onClick={conflict ? () => setEdit(null) : reload}
							>
								{conflict ? "Discard edits" : "Reload receipt"}
							</Button>
						</AlertDescription>
					</Alert>
				)}
				<div className="grid gap-6 md:grid-cols-2">
					<ReceiptPreview
						id={receipt.id}
						digest={receipt.digest}
						filename={receipt.filename}
						actions={
							<ReceiptImageActions
								revision={receipt.revision}
								readOnly={readOnly}
								mutationState={imageMutation}
								onReplace={async (image, revision) => {
									await actions.replace.mutateAsync({
										id: receipt.id,
										revision,
										image,
									});
									setEdit(null);
									setError(null);
									guard.dismissConfirm();
									actions.extract.reset();
									actions.review.reset();
								}}
								onDelete={async () => {
									await actions.remove.mutateAsync(receipt.id);
									onClose();
								}}
							/>
						}
					/>
					<div className="flex min-w-0 flex-col gap-5">
						{!readOnly && (
							<ReceiptExtractionAction
								status={extractionStatus}
								disabled={busy || dirty}
								onExtract={() => {
									setError(null);
									actions.extract.mutate(receipt.id);
								}}
							/>
						)}
						{payload.diagnostics?.length ||
						receipt.extraction?.diagnostics?.length ? (
							<Alert
								variant="default"
								className={cn(
									"border-warning-border bg-warning-bg text-warning-text",
								)}
							>
								<AlertDescription className="text-warning-text">
									<ul className="list-disc space-y-2 pl-4 text-sm">
										{[
											...(payload.diagnostics ?? []),
											...(receipt.extraction?.diagnostics ?? []),
										].map((message, index) => (
											<li key={index}>{message}</li>
										))}
									</ul>
								</AlertDescription>
							</Alert>
						) : null}
						<form
							onSubmit={(event) => void save(event)}
							className="flex flex-col gap-5"
						>
							<FieldSet
								disabled={readOnly || busy}
								className="grid min-w-0 gap-3 sm:grid-cols-2"
							>
								<FieldLegend>Receipt details</FieldLegend>
								<ReceiptField
									id={`${fieldPrefix}-merchant`}
									label="Merchant"
									className="sm:col-span-2"
								>
									{(id) => (
										<Input
											id={id}
											name="merchant"
											value={draft.merchant}
											maxLength={200}
											required
											onChange={(event) =>
												update({ merchant: event.target.value })
											}
										/>
									)}
								</ReceiptField>
								<ReceiptField id={`${fieldPrefix}-date`} label="Receipt date">
									{(id) => (
										<Input
											id={id}
											name="date"
											type="date"
											value={draft.date}
											required
											onChange={(event) => update({ date: event.target.value })}
										/>
									)}
								</ReceiptField>
								<ReceiptField id={`${fieldPrefix}-currency`} label="Currency">
									{(id) => (
										<Select
											name="currency"
											value={draft.currency}
											required
											onValueChange={(value) =>
												update({ currency: value ?? "" })
											}
										>
											<SelectTrigger id={id}>
												<SelectValue>
													{draft.currency === "USD"
														? "USD"
														: "Unknown — verify"}
												</SelectValue>
											</SelectTrigger>
											<SelectContent>
												<SelectItem value="">Unknown — verify</SelectItem>
												<SelectItem value="USD">USD</SelectItem>
											</SelectContent>
										</Select>
									)}
								</ReceiptField>
								<ReceiptField id={`${fieldPrefix}-total`} label="Total (USD)">
									{(id) => (
										<Input
											id={id}
											name="total"
											inputMode="decimal"
											value={draft.total}
											required
											onChange={(event) =>
												update({ total: event.target.value })
											}
										/>
									)}
								</ReceiptField>
								<ReceiptField
									id={`${fieldPrefix}-subtotal`}
									label="Subtotal (USD)"
								>
									{(id) => (
										<Input
											id={id}
											name="subtotal"
											inputMode="decimal"
											value={draft.subtotal}
											onChange={(event) =>
												update({ subtotal: event.target.value })
											}
										/>
									)}
								</ReceiptField>
								<ReceiptField id={`${fieldPrefix}-tax`} label="Tax (USD)">
									{(id) => (
										<Input
											id={id}
											name="tax"
											inputMode="decimal"
											value={draft.tax}
											onChange={(event) => update({ tax: event.target.value })}
										/>
									)}
								</ReceiptField>
								<ReceiptField id={`${fieldPrefix}-tip`} label="Tip (USD)">
									{(id) => (
										<Input
											id={id}
											name="tip"
											inputMode="decimal"
											value={draft.tip}
											onChange={(event) => update({ tip: event.target.value })}
										/>
									)}
								</ReceiptField>
								<ReceiptField
									id={`${fieldPrefix}-discount`}
									label="Discount (USD)"
								>
									{(id) => (
										<Input
											id={id}
											name="discount"
											inputMode="decimal"
											value={draft.discount}
											onChange={(event) =>
												update({ discount: event.target.value })
											}
										/>
									)}
								</ReceiptField>
							</FieldSet>
							<ReceiptItems
								items={draft.items}
								disabled={readOnly || busy}
								onChange={(items) => update({ items })}
							/>
							{!readOnly && (
								<div className="flex flex-wrap gap-2 border-t border-border pt-4">
									<Button
										type="submit"
										name="action"
										value="confirm"
										variant="secondary"
										disabled={busy || conflict}
									>
										Confirm receipt
									</Button>
									<Button
										type="submit"
										name="action"
										value="draft"
										variant="secondary"
										formNoValidate
										disabled={busy || conflict}
									>
										Save draft
									</Button>
									{dirty && (
										<Button
											variant="secondary"
											disabled={busy}
											onClick={() => {
												setEdit(null);
												setError(null);
											}}
										>
											Discard edits
										</Button>
									)}
								</div>
							)}
						</form>
						{receipt.extraction && (
							<ReceiptExtractionEvidence extraction={receipt.extraction} />
						)}
					</div>
				</div>
				<DiscardConfirm
					open={guard.confirming}
					onContinue={guard.dismissConfirm}
					onDiscard={onClose}
					busy={busy}
				/>
			</DialogContent>
		</Dialog>
	);
}
