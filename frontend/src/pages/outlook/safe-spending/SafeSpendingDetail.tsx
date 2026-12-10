import { LoaderCircle, Save, X } from "lucide-react";
import { useContext, useId } from "react";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SessionContext } from "@/auth/sessionContext.ts";
import { useFinancialProfile } from "@/state/useFinancialProfile.ts";
import { useUserReadOnly } from "@/state/useUserScope.ts";
import { useTransferLinks } from "@/state/analyses.ts";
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
import {
	emptySafeSpendingAutomatic,
	type SafeSpendingAutomatic,
} from "./useSafeSpendingSelections.ts";
import {
	activePeriodCaption,
	isSafeSpendingDetailsTab,
	type SafeSpendingDetailTab,
} from "./safeSpendingDetailModel.ts";
import type { SafeSpendingActivity } from "./safeSpendingActivity.ts";
import { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

/**
 * Connected safe-spending detail sheet. Its preview owns the shared settings,
 * summary, saved rows and activity; callers pass routing plus the shared sort.
 */
export function SafeSpendingDetail({
	tab,
	onTabChange,
	onClose,
	settingsState,
	summary,
	activity,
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
	activity: SafeSpendingActivity | undefined;
	accounts: Account[];
	transactions: Transaction[] | null;
	transactionOrder: TransactionOrder;
	onTransactionOrderChange: (order: TransactionOrder) => void;
}) {
	const formId = useId();
	const session = useContext(SessionContext)?.session ?? null;
	const financialProfile = useFinancialProfile(session);
	const readOnly = useUserReadOnly();
	const transferLinks = useTransferLinks();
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

	return (
		<>
			<SafeSpendingDetailShell
				tab={tab}
				onTabChange={onTabChange}
				counts={{ details: activity?.count }}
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
						{transferLinks.isError ? (
							<RetryAlert
								alertLabel="Safe spending transactions"
								message={
									<>
										Transactions could not be loaded. The Safe Spending budget
										is still available.
									</>
								}
								retryLabel="Retry transactions"
								onRetry={
									transferLinks.isFetching
										? undefined
										: () => void transferLinks.refetch()
								}
							/>
						) : !activity || !summary ? (
							<div className="grid content-start gap-3" aria-busy="true">
								<Skeleton className="h-32 w-full" />
								<p role="status" className="m-0 text-sm text-muted-foreground">
									Loading transactions…
								</p>
							</div>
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
