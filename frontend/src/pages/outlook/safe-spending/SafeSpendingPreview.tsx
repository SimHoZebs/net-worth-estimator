import { CalendarDays, ChevronRight, Wallet } from "lucide-react";
import { useMemo, useState } from "react";
import { Button } from "@/components/ui/button.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import {
	Empty,
	EmptyDescription,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import {
	Card,
	CardAction,
	CardContent,
	CardHeader,
	CardTitle,
} from "@/components/ui/card.tsx";
import {
	DEFAULT_TRANSACTION_ORDER,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";
import type { Account } from "@/domain/model.ts";
import {
	useSavedSchedules,
	useSavedTransactionsForAccounts,
} from "@/state/savedState.ts";
import { useTransferLinks } from "@/state/analyses.ts";
import type { SafeSpendingDetailTab } from "./safeSpendingDetailModel.ts";
import { useSafeSpendingSettings } from "@/state/useSafeSpendingSettings.ts";
import {
	SAFE_SPENDING_LABELS as labels,
	transactionCycleLabel,
} from "./safeSpendingLabels.ts";
import { useSafeSpendingSummary } from "@/state/useSafeSpendingSummary.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";
import { SafeSpendingDetail } from "./SafeSpendingDetail.tsx";
import { useSafeSpendingActivity } from "./useSafeSpendingActivity.ts";


function SafeSpendingCardHeader({ action }: { action?: React.ReactNode }) {
	return (
		<CardHeader>
			<CardTitle>
				<h2 className="flex min-h-8 items-center gap-2 [overflow-wrap:anywhere]">
					<CalendarDays
						size={16}
						className="shrink-0 text-muted-foreground"
						aria-hidden="true"
					/>
					{labels.title}
				</h2>
			</CardTitle>
			{action}
		</CardHeader>
	);
}

export function SafeSpendingPreview({
	accounts,
	detail,
	onDetail,
	onTabChange,
}: {
	accounts: Account[] | null;
	detail: SafeSpendingDetailTab | null;
	onDetail: (tab: SafeSpendingDetailTab | null) => void;
	onTabChange: (tab: SafeSpendingDetailTab) => void;
}) {
	const transactions = useSavedTransactionsForAccounts(accounts);
	const savedSchedules = useSavedSchedules();
	const settingsState = useSafeSpendingSettings();
	const summary = useSafeSpendingSummary();
	const transferLinks = useTransferLinks();
	const settings = settingsState.saved;
	const [transactionOrder, setTransactionOrder] = useState<TransactionOrder>(
		DEFAULT_TRANSACTION_ORDER,
	);
	const accountList = useMemo(() => accounts ?? [], [accounts]);
	const noCashAccount = summary.data?.reasons?.includes("cash-accounts-missing") ?? false;
	const schedules = useMemo(() => savedSchedules ?? [], [savedSchedules]);
	const activity = useSafeSpendingActivity({
		accounts,
		transactions,
		schedules,
		settings,
		summary: summary.data,
		transferLinks: transferLinks.data,
		transferLinksError: transferLinks.isError,
		order: transactionOrder,
	});

	if (settingsState.error)
		return (
			<Alert variant="destructive" aria-label="Safe spending settings">
				<AlertDescription>
					Budget settings could not be loaded.
				</AlertDescription>
				<Button variant="link" onClick={settingsState.retry}>
					Retry
				</Button>
			</Alert>
		);

	return (
		<>
			<Card role="region" aria-label={labels.title}>
				<SafeSpendingCardHeader
					action={
						<CardAction>
							<Button
								variant="link"
								disabled={settingsState.pending}
								onClick={() => onDetail("configure")}
							>
								Configure
							</Button>
						</CardAction>
					}
				/>
				<CardContent className="grid content-start gap-4">
					{summary.isError && !summary.data ? (
						<Alert variant="destructive" aria-label="Safe spending evidence">
							<AlertDescription>
								Safe spending evidence could not be loaded.
							</AlertDescription>
							<Button variant="link" onClick={() => void summary.refetch()}>
								Retry evidence
							</Button>
						</Alert>
					) : !summary.data || summary.isPending || settingsState.pending ? (
						<div aria-busy="true">
							<Skeleton className="h-32 w-full" />
						</div>
					) : noCashAccount ? (
						<Empty>
							<EmptyHeader>
								<EmptyMedia variant="icon">
									<Wallet aria-hidden="true" />
								</EmptyMedia>
								<EmptyTitle>Configure a cash account</EmptyTitle>
								<EmptyDescription>
									Safe spending needs a cash account with a recorded
									balance before it can show a spending allowance.
								</EmptyDescription>
							</EmptyHeader>
							<Button variant="link" onClick={() => onDetail("configure")}>
								Configure Safe Spending
							</Button>
						</Empty>
					) : (
						<>
							<SafeSpendingBudget
								summary={summary.data}
								savingsTarget={settings.savingsTarget}
							/>
							<Button
								variant="link"
								className="justify-start gap-1 p-0 text-sm"
								onClick={() => onDetail("transactions")}
							>
								{transactionCycleLabel(activity?.count)}
								<ChevronRight size={14} aria-hidden="true" />
							</Button>
						</>
					)}
				</CardContent>
			</Card>
			{detail && (
				<SafeSpendingDetail
					tab={detail}
					onTabChange={onTabChange}
					onClose={() => onDetail(null)}
					settingsState={settingsState}
					summary={summary.data}
					activity={activity}
					accounts={accountList}
					schedules={schedules}
					transactions={transactions}
					transferLinks={transferLinks}
					transactionOrder={transactionOrder}
					onTransactionOrderChange={setTransactionOrder}
				/>
			)}
		</>
	);
}
