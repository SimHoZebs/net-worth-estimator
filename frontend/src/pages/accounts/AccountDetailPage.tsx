import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, useRouter } from "@tanstack/react-router";
import { useAccountEdit } from "../../components/activity/useAccountEdit.ts";
import { AccountBalanceValue } from "../../components/activity/AccountBalanceValue.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { accountTransactions } from "../../domain/accountActivity.ts";
import { isHistoricalTransaction, type Account } from "../../domain/model.ts";
import type { EditorTarget } from "../../domain/accountEdits.ts";
import {
	DEFAULT_PROJECTION_YEARS,
	useRemoteProjection,
} from "../../state/useRemoteProjection.ts";
import { useSchedules } from "../../state/workspaceResources.ts";
import { AccountIcon } from "../../components/AccountIcon.tsx";
import { AccountDetails } from "../../components/activity/AccountDetails.tsx";
import { CardStatementsList } from "../../components/activity/CardStatementsList.tsx";
import { LoanDetails } from "../../components/activity/LoanDetails.tsx";
import {
	CardKindSuggestion,
	focusAccountKindPicker,
} from "../../components/activity/CardKindSuggestion.tsx";
import { useCardKindSuggestion } from "../../state/cardKindSuggestion.ts";
import {
	accountBalanceHeaderData,
	componentIds,
	isGroupedDisplay,
} from "../../domain/accountDisplay.ts";
import { RecurringRules } from "../../components/activity/RecurringRules.tsx";
import { Transactions } from "../../components/activity/Transactions.tsx";
import { AccountBalances } from "./AccountBalances.tsx";
import { AccountDeleteSection } from "./AccountDeleteSection.tsx";
import { focusAccountSearchOnNextMount } from "./accountSearchFocus.ts";
import {
	Tabs,
	TabsContent,
	TabsList,
	TabsTrigger,
} from "@/components/ui/tabs.tsx";
import {
	useSavedAccounts,
	useSavedScheduleTransactions,
	useSavedStartDate,
	useSavedTransactions,
} from "../../state/savedState.ts";
import { useUserReadOnly } from "../../state/useUserScope.ts";
import { useWorkspaceOverlayActions } from "../../workspace/useWorkspaceOverlayActions.ts";
import { useBreadcrumbSlot } from "../../workspace/breadcrumbSlot.tsx";
import { Button } from "@/components/ui/button.tsx";
import { DiscardConfirm } from "../../components/editors/EditorDialog.tsx";
import { EditorActionBar } from "../../components/editors/EditorActionBar.tsx";
import { ArrowLeft } from "lucide-react";
import { cn } from "@/lib/utils.ts";

/** Resolved account detail with editing, projections, and all account tabs. */
function AccountDetailContent({
	account,
	accounts,
	onClose,
	onEdit,
}: {
	account: Account;
	accounts: Account[];
	onClose: () => void;
	onEdit: (target: EditorTarget) => void;
}) {
	const transactions = useSavedTransactions();
	const startDate = useSavedStartDate();
	const readOnly = useUserReadOnly();
	const locked = readOnly || account.readOnly || isGroupedDisplay(account);
	// A synced account's name is owner config, so the owner may rename it.
	// Grouped loan displays stay locked, as does a shared workspace's view.
	const nameEditable =
		account.readOnly && !isGroupedDisplay(account) && !readOnly;
	const edit = useAccountEdit(account, locked, nameEditable);
	const kindSuggestion = useCardKindSuggestion(account.id, account.kind);
	const actionsVisible = edit.dirty || edit.saving;
	const accountNameRef = useRef<HTMLInputElement>(null);
	const saveButtonRef = useRef<HTMLButtonElement>(null);
	const sectionRef = useRef<HTMLElement>(null);
	const actionBarRef = useRef<HTMLDivElement>(null);
	const saveHadFocus = useRef(false);
	const savingStarted = useRef(false);
	useEffect(() => {
		if (edit.saving) {
			savingStarted.current = true;
			return;
		}
		if (savingStarted.current && !actionsVisible && saveHadFocus.current) {
			accountNameRef.current?.focus();
		}
		savingStarted.current = false;
		saveHadFocus.current = false;
	}, [actionsVisible, edit.saving]);
	useLayoutEffect(() => {
		const section = sectionRef.current;
		const bar = actionBarRef.current;
		if (!section || !bar) return;
		const updateClearance = () => {
			section.style.setProperty(
				"--account-action-bar-height",
				`${bar.getBoundingClientRect().height}px`,
			);
		};
		updateClearance();
		const observer = new ResizeObserver(updateClearance);
		observer.observe(bar);
		return () => {
			observer.disconnect();
			section.style.removeProperty("--account-action-bar-height");
		};
	}, [actionsVisible]);
	const [pendingEdit, setPendingEdit] = useState<EditorTarget | null>(null);
	const requestEdit = (target: EditorTarget) => {
		if (edit.saving) return;
		if (edit.dirty) {
			setPendingEdit(target);
			edit.setConfirmCancel(true);
			return;
		}
		onEdit(target);
	};
	const requestClose = () => {
		if (edit.saving) return;
		setPendingEdit(null);
		if (edit.dirty) {
			edit.setConfirmCancel(true);
			return;
		}
		onClose();
	};
	const reviewKindSuggestion = () => {
		if (edit.saving) return;
		// Review lands on the existing picker with the current kind intact.
		// Saving the chosen kind stays with the account form below.
		focusAccountKindPicker(edit.formId);
	};
	const breadcrumbSlot = useBreadcrumbSlot();
	const breadcrumb = (
		<nav aria-label="Breadcrumb">
			<ol className="m-0 flex min-w-0 list-none flex-nowrap items-center gap-2 p-0 text-xs">
				<li className="flex-none">
					<Link
						to="/accounts"
						className="text-muted-foreground hover:text-foreground hover:underline hover:underline-offset-4"
					>
						Accounts
					</Link>
				</li>
				<li aria-hidden="true" className="flex-none text-muted-foreground">
					/
				</li>
				<li
					aria-current="page"
					title={account.name}
					className="min-w-0 max-w-[32ch] truncate font-medium"
				>
					{account.name}
				</li>
			</ol>
		</nav>
	);
	// Recorded facts render from saved rows alone. The projection loads only
	// after the viewer asks for projected activity.
	const [projectionRequested, setProjectionRequested] = useState(false);
	const projectionQuery = useRemoteProjection({
		years: DEFAULT_PROJECTION_YEARS,
		ranges: false,
		enabled: projectionRequested,
	});
	const projection =
		projectionQuery.base instanceof Error || projectionQuery.base === null
			? null
			: projectionQuery.base;
	const occurrences = useMemo(
		() =>
			transactions && startDate
				? accountTransactions({
						accountId: account.id,
						accounts,
						transactions,
						startDate,
						projection,
					})
				: [],
		[account.id, accounts, transactions, startDate, projection],
	);
	const rulesQuery = useSchedules();
	const rules = rulesQuery.data?.schedules ?? null;
	const accountRules = useMemo(
		() =>
			(rules ?? []).filter((rule) =>
				componentIds(account).some(
					(id) =>
						rule.sourceAccountId === id ||
						(rule.destinations ?? []).includes(id),
				),
			),
		[rules, account],
	);
	// Recurring rows read the boundary-mapped schedules and keep the ones
	// touching this account; reuse the accountRules ids instead of a second
	// account matcher.
	const scheduleTransactions = useSavedScheduleTransactions();
	const accountRuleIds = useMemo(
		() => new Set(accountRules.map((rule) => rule.id)),
		[accountRules],
	);
	const recurring = useMemo(
		() =>
			(scheduleTransactions ?? []).filter((row) => accountRuleIds.has(row.id)),
		[scheduleTransactions, accountRuleIds],
	);
	// The activity tab maps projected occurrences back to their saved
	// definition, and both transactions and rules own occurrences.
	const savedState = useMemo(
		() => [...(transactions ?? []), ...recurring],
		[transactions, recurring],
	);
	// Saved rows alone decide whether projected activity can exist: a
	// recurring rule or future-dated record for this account. No projection
	// is involved, so the source select stays available even with zero
	// recorded facts.
	const canRequestProjection = useMemo(
		() =>
			accountRules.length > 0 ||
			(!!startDate &&
				!!transactions?.some(
					(transaction) =>
						!isHistoricalTransaction(transaction, startDate) &&
						componentIds(account).some(
							(id) => transaction.fromId === id || transaction.toId === id,
						),
				)),
		[accountRules, transactions, account, startDate],
	);
	// Card statements own a dedicated tab for eligible cards. Grouped loan
	// displays and every other kind keep the original three-tab layout.
	const showStatementsTab =
		account.kind === "credit_card" && !isGroupedDisplay(account);
	if (!transactions || !startDate) {
		return <p role="status">Loading accounts…</p>;
	}
	return (
		<section
			ref={sectionRef}
			aria-label="Account details"
			className={cn(
				"grid min-w-0 gap-6 [&>*]:min-w-0",
				actionsVisible &&
					// Single-row bar: 1px border + 12px top + 44px actions + the
					// safe-area-aware bottom padding. The measured variable
					// covers wrapped rows; the fallback covers first paint.
					"max-sm:pb-[max(var(--account-action-bar-height,69px),calc(57px_+_max(12px,env(safe-area-inset-bottom))))]",
			)}
		>
			{breadcrumbSlot ? createPortal(breadcrumb, breadcrumbSlot) : null}
			<div className="flex flex-wrap items-start justify-between gap-4">
				<div className="flex min-w-0 items-center gap-3">
					<AccountIcon account={account} size="lg" />
					<Input
						ref={accountNameRef}
						id={`${edit.formId}-name`}
						aria-label="Account name"
						name="name"
						type="text"
						inputMode="text"
						enterKeyHint="done"
						autoComplete="off"
						required
						maxLength={100}
						value={edit.draft.name}
						onChange={(event) =>
							edit.update({ name: event.target.value }, "name")
						}
						readOnly={(locked && !nameEditable) || edit.saving}
						form={edit.formId}
						className="min-w-0 flex-1 text-lg font-semibold max-sm:min-h-11"
					/>
				</div>
				<form
					id={edit.formId}
					className="min-w-0"
					onSubmit={(event) => {
						saveHadFocus.current =
							document.activeElement === saveButtonRef.current;
						void edit.submit(event);
					}}
				>
					{(() => {
						// The header shows both recorded bases. Manual accounts keep
						// the balance editor; synced or grouped accounts get the
						// read-only figures. The form stays mounted so the name
						// field and the save controls keep working in every branch.
						if (!account.readOnly && !isGroupedDisplay(account)) {
							return <AccountBalanceValue edit={edit} readOnly={locked} />;
						}
						return (
							<div className="min-w-0 pt-1 pb-2 text-left md:text-right">
								<AccountBalances
									data={accountBalanceHeaderData(account)}
									columns={2}
									emphasis="uniform"
								/>
							</div>
						);
					})()}
				</form>
			</div>
			<Tabs
				defaultValue="transactions"
				className="gap-0 sm:grid sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center sm:gap-x-4"
			>
				<TabsList
					variant="line"
					scrollable
					aria-label="Account view"
					className="mb-0 min-w-0 flex-1 gap-6 max-sm:gap-5 sm:col-start-1 sm:row-start-1"
				>
					<TabsTrigger value="transactions" className="flex-none">
						Transactions
						<Badge variant="secondary">{occurrences.length}</Badge>
					</TabsTrigger>
					<TabsTrigger value="recurring" className="flex-none">
						Recurring
						<Badge variant="secondary">{recurring.length}</Badge>
					</TabsTrigger>
					{showStatementsTab && (
						<TabsTrigger value="statements" className="flex-none">
							Statements
						</TabsTrigger>
					)}
					<TabsTrigger value="details" className="flex-none">
						Details
					</TabsTrigger>
				</TabsList>
				<TabsContent
					value="transactions"
					className="flex min-w-0 flex-col gap-4 sm:col-span-2 sm:row-start-2"
				>
					<Transactions
						occurrences={occurrences}
						rows={savedState}
						accounts={accounts}
						startDate={startDate}
						readOnly={readOnly}
						onEdit={requestEdit}
						onSourceChange={(source) => {
							if (source !== "historical") setProjectionRequested(true);
						}}
						canRequestProjection={canRequestProjection}
						projected={{
							loading: projectionRequested && projectionQuery.loading,
							error: projectionRequested
								? (projectionQuery.baseError ?? null)
								: null,
							requested: projectionRequested,
							retry: projectionQuery.retryProjection,
						}}
					/>
				</TabsContent>
				<TabsContent
					value="recurring"
					className="flex min-w-0 flex-col gap-4 sm:col-span-2 sm:row-start-2"
				>
					{rulesQuery.isPending ? (
						<p role="status">Loading recurring transactions…</p>
					) : rulesQuery.isError ? (
						<p role="alert">
							Recurring transactions could not be loaded.{" "}
							<Button
								type="button"
								variant="secondary"
								size="sm"
								onClick={() => void rulesQuery.refetch()}
							>
								Retry
							</Button>
						</p>
					) : (
						<RecurringRules
							account={account}
							accounts={accounts}
							rules={accountRules}
							startDate={startDate}
							readOnly={readOnly}
							onEdit={requestEdit}
						/>
					)}
				</TabsContent>
				{showStatementsTab && (
					<TabsContent
						value="statements"
						className="flex min-w-0 flex-col gap-4 sm:col-span-2 sm:row-start-2"
					>
						<CardStatementsList
							key={`statements-${account.id}`}
							accountId={account.id}
						/>
					</TabsContent>
				)}
				<TabsContent
					value="details"
					className="flex min-w-0 flex-col gap-4 sm:col-span-2 sm:row-start-2"
				>
					{kindSuggestion.finding && (
						<CardKindSuggestion
							finding={kindSuggestion.finding}
							readOnly={locked}
							busy={kindSuggestion.dismissing}
							onReview={reviewKindSuggestion}
							onDismiss={() => void kindSuggestion.dismiss()}
						/>
					)}
					{isGroupedDisplay(account) ? (
						<LoanDetails
							account={account}
							readOnly={readOnly}
							onEdit={requestEdit}
						/>
					) : (
						<AccountDetails
							key={account.id}
							account={account}
							edit={edit}
							readOnly={readOnly}
						/>
					)}
					<AccountDeleteSection
						account={account}
						readOnly={readOnly}
						busy={edit.saving}
						dirty={edit.dirty}
						onDeleted={onClose}
					/>
				</TabsContent>
				{actionsVisible && (
					<EditorActionBar
						ref={actionBarRef}
						data-account-action-bar
						surface="page"
						onCancel={requestClose}
						saveLabel="Save changes"
						saving={edit.saving}
						saveDisabled={edit.saveBlocked || !edit.dirty}
						form={edit.formId}
						saveButtonRef={saveButtonRef}
						className="ml-auto shrink-0 max-sm:fixed max-sm:inset-x-0 max-sm:bottom-0 max-sm:z-(--z-local) max-sm:w-full sm:col-start-2 sm:row-start-1 sm:self-center sm:border-0 sm:bg-transparent sm:p-0"
					/>
				)}
			</Tabs>
			{edit.error && (
				<Alert variant="destructive">
					<AlertDescription>{edit.error}</AlertDescription>
				</Alert>
			)}
			{edit.saving && (
				<p role="status" className="text-xs text-muted-foreground">
					Saving…
				</p>
			)}
			<DiscardConfirm
				open={edit.confirmCancel}
				title="Discard unsaved changes?"
				description="Closing now loses the edits in this form. Continue editing to keep them, or discard them."
				onContinue={() => {
					setPendingEdit(null);
					edit.setConfirmCancel(false);
				}}
				onDiscard={() => {
					edit.reset();
					setPendingEdit(null);
					if (pendingEdit) onEdit(pendingEdit);
					else onClose();
				}}
			/>
		</section>
	);
}

/** Resolve the account before mounting its detail. */
export function AccountDetailView({
	accountId,
	onClose,
	onEdit,
}: {
	accountId: string;
	onClose: () => void;
	onEdit: (target: EditorTarget) => void;
}) {
	const router = useRouter();
	const accounts = useSavedAccounts();
	if (!accounts) {
		return <p role="status">Loading accounts…</p>;
	}
	const account = accounts.find(
		(item) => item.id === accountId && !item.archived,
	);
	if (!account) {
		return (
			<section aria-label="Account details" className="grid gap-4 p-6">
				<h2 className="text-2xl">Account not found</h2>
				<p>Account missing or unavailable in this workspace.</p>
				<div>
					<Button
						variant="secondary"
						onClick={() => void router.navigate({ to: "/accounts" })}
					>
						<ArrowLeft size={16} aria-hidden="true" />
						Back to accounts
					</Button>
				</div>
			</section>
		);
	}
	return (
		<AccountDetailContent
			account={account}
			accounts={accounts}
			onClose={onClose}
			onEdit={onEdit}
		/>
	);
}

/** Route wrapper supplies routing callbacks and preserves keyed account remounts. */
export function AccountDetailPage({ accountId }: { accountId: string }) {
	const router = useRouter();
	const overlays = useWorkspaceOverlayActions();
	return (
		<AccountDetailView
			key={accountId}
			accountId={accountId}
			onClose={() => {
				focusAccountSearchOnNextMount();
				void router.navigate({ to: "/accounts" });
			}}
			onEdit={overlays.openEditor}
		/>
	);
}
