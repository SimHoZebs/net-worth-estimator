import { LoaderCircle, Save, X } from "lucide-react";
import { useContext, useId } from "react";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";
import { SessionContext } from "@/auth/sessionContext.ts";
import { useFinancialProfile } from "@/state/useFinancialProfile.ts";
import { useUserReadOnly } from "@/state/useUserScope.ts";
import {
	useSavedSchedules,
	useSavedScheduleTransactions,
} from "@/state/savedState.ts";
import type { SafeSpendingSettingsState } from "@/state/useSafeSpendingSettings.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import type { TransactionOrder } from "@/domain/transactionSort.ts";
import { Button } from "@/components/ui/button.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { SheetClose } from "@/components/ui/sheet.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import {
	DiscardConfirm,
	useDiscardGuard,
} from "../../../components/editors/EditorDialog.tsx";
import { SafeSpendingConfigurePanel } from "./SafeSpendingConfigurePanel.tsx";
import { SafeSpendingActivityPanel } from "./SafeSpendingActivityPanel.tsx";
import { SafeSpendingBreakdown } from "./SafeSpendingBreakdown.tsx";
import { SafeSpendingDetailShell } from "./SafeSpendingDetailShell.tsx";
import { SafeSpendingSpendingPanel } from "./SafeSpendingSpendingPanel.tsx";
import {
	emptySafeSpendingAutomatic,
	type SafeSpendingAutomatic,
} from "./useSafeSpendingSelections.ts";
import {
	activePeriodCaption,
	isSafeSpendingDetailsTab,
	type SafeSpendingDetailTab,
} from "./safeSpendingDetailModel.ts";
import { toSafeSpendingActivity } from "./safeSpendingActivity.ts";
import { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

/**
 * Connected safe-spending detail sheet. Its preview owns the shared settings,
 * summary, saved rows and spending review; callers pass routing plus the
 * shared sort. Details renders the review's server-selected activity and
 * Spending renders its anchored aggregates, both from the one review read.
 */
export function SafeSpendingDetail({
	tab,
	onTabChange,
	onClose,
	settingsState,
	summary,
	review,
	reviewError = false,
	reviewFetching = false,
	onRetryReview,
	accounts,
	transactions,
	transactionOrder,
	onTransactionOrderChange,
}: {
	tab: SafeSpendingDetailTab;
	onTabChange: (tab: SafeSpendingDetailTab) => void;
	onClose: () => void;
	settingsState: SafeSpendingSettingsState;
	summary: SafeSpendingSummary | undefined;
	review: SpendingReview | undefined;
	reviewError?: boolean;
	reviewFetching?: boolean;
	onRetryReview?: () => void;
	accounts: Account[];
	transactions: Transaction[] | null;
	transactionOrder: TransactionOrder;
	onTransactionOrderChange: (order: TransactionOrder) => void;
}) {
	const formId = useId();
	const session = useContext(SessionContext)?.session ?? null;
	const financialProfile = useFinancialProfile(session);
	const readOnly = useUserReadOnly();
	const savedSchedules = useSavedSchedules();
	const schedules = savedSchedules ?? [];
	// Rule rows read the boundary mapping; raw schedules stay for settings.
	const displayRules = useSavedScheduleTransactions();
	const savedRows = [...(transactions ?? []), ...(displayRules ?? [])];

	const settings = settingsState.saved;
	const settingsReady = !settingsState.pending && !settingsState.error;
	// The configure draft resolves null stored dimensions from the
	// server-owned automatic sets. Without a summary the automatic sets are
	// unknown: toggles still work, but pressed states cannot reflect them.
	const automatic: SafeSpendingAutomatic = summary
		? {
				cards: summary.effectiveCardAccountIds ?? [],
				cash: summary.effectiveCashAccountIds ?? [],
				bills: summary.effectiveBillScheduleIds ?? [],
				income: summary.effectiveIncomeScheduleIds ?? [],
				candidateBills: summary.candidateBillScheduleIds ?? [],
				candidateIncome: summary.candidateIncomeScheduleIds ?? [],
				candidateCards: summary.candidateCardAccountIds ?? [],
				candidateCash: summary.candidateCashAccountIds ?? [],
			}
		: emptySafeSpendingAutomatic;
	const draft = useSafeSpendingDraft({
		settings,
		updateSettings: settingsState.updateSettings,
		accounts,
		schedules,
		automatic,
	});
	const guard = useDiscardGuard({ dirty: draft.dirty, busy: draft.saving });
	const caption = summary
		? activePeriodCaption({
				start: summary.periodStart,
				end: summary.nextPaycheck ?? summary.cashAsOf,
			})
		: undefined;
	const activity =
		review && summary
			? toSafeSpendingActivity({
					activity: review.activity,
					savedTransactions: savedRows,
					accounts,
					order: transactionOrder,
				})
			: undefined;

	const reviewAlert = (
		<RetryAlert
			alertLabel="Safe spending transactions"
			message={
				<>
					Transactions could not be loaded. The Safe Spending budget is still
					available.
				</>
			}
			retryLabel="Retry transactions"
			onRetry={reviewFetching || !onRetryReview ? undefined : onRetryReview}
		/>
	);
	const reviewLoading = (
		<div className="grid content-start gap-3" aria-busy="true">
			<Skeleton className="h-32 w-full" />
			<p role="status" className="m-0 text-sm text-muted-foreground">
				Loading transactions…
			</p>
		</div>
	);

	return (
		<>
			<SafeSpendingDetailShell
				tab={tab}
				onTabChange={onTabChange}
				counts={{ details: review?.activity.count }}
				caption={caption}
				onClose={() => guard.requestClose(onClose)}
				headerStatus={
					draft.saving ? (
						<span role="status" aria-live="polite">
							Saving changes…
						</span>
					) : undefined
				}
				headerActions={
					<>
						{tab === "configure" && (
							<Button
								type="submit"
								form={formId}
								size="icon-sm"
								disabled={!settingsReady || !draft.dirty || draft.saving}
								aria-busy={draft.saving}
							>
								{draft.saving ? (
									<LoaderCircle
										className="motion-safe:animate-spin"
										aria-hidden="true"
									/>
								) : (
									<Save aria-hidden="true" />
								)}
								<span className="sr-only">Save</span>
							</Button>
						)}
						<SheetClose
							disabled={draft.saving}
							render={<Button type="button" variant="ghost" size="icon-sm" />}
						>
							<X aria-hidden="true" />
							<span className="sr-only">Close</span>
						</SheetClose>
					</>
				}
			>
				{isSafeSpendingDetailsTab(tab) && (
					<div className="grid content-start gap-6">
						{summary && (
							<SafeSpendingBreakdown summary={summary} accounts={accounts} />
						)}
						{reviewError ? (
							reviewAlert
						) : !activity || !summary ? (
							reviewLoading
						) : (
							<SafeSpendingActivityPanel
								key={tab}
								activity={activity}
								summary={summary}
								accounts={accounts}
								transactions={savedRows}
								readOnly={readOnly}
								transactionOrder={transactionOrder}
								onTransactionOrderChange={onTransactionOrderChange}
							/>
						)}
					</div>
				)}
				{tab === "spending" && (
					<div className="grid content-start gap-6">
						{reviewError ? (
							reviewAlert
						) : !review ? (
							reviewLoading
						) : (
							<SafeSpendingSpendingPanel
								review={review}
								accounts={accounts}
								transactions={savedRows}
								readOnly={readOnly}
								transactionOrder={transactionOrder}
							/>
						)}
					</div>
				)}
				{tab === "configure" && (
					<SafeSpendingConfigurePanel
						formId={formId}
						draft={draft}
						disabled={!settingsReady || draft.saving}
						monthlySavingsGoal={financialProfile.profile?.monthlySavingsGoal}
					/>
				)}
			</SafeSpendingDetailShell>
			<DiscardConfirm
				open={guard.confirming}
				onContinue={guard.dismissConfirm}
				onDiscard={onClose}
				busy={draft.saving}
			/>
		</>
	);
}
