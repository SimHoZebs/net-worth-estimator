import { AlertCircle } from "lucide-react";
import { useState } from "react";
import type { AnalysisChange } from "@/api/generated/model/analysisChange.ts";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { AnalysisStatus } from "@/api/generated/model/analysisStatus.ts";
import { findingLabel, providerLabel } from "@/domain/analysisFindings.ts";
import { Badge } from "@/components/ui/badge.tsx";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemTitle,
} from "@/components/ui/item.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { cn } from "@/lib/utils.ts";
import { analysisIsActive, useWorkspaceActivity } from "../state/activity.ts";
import { useAnalysisFindings } from "../state/analyses.ts";
import { useTransactionCatalog } from "../state/workspaceResources.ts";
import { AccountClassificationNotices } from "./AccountClassificationNotices.tsx";

const analysisLabels: Record<string, string> = {
	bnpl: "Buy now, pay later",
	"card-kind": "Card kind",
	payments: "Payments and income evidence",
	recurring: "Recurring activity",
	transfer: "Transfers",
};

const stateLabels: Record<string, string> = {
	idle: "Idle",
	queued: "Queued",
	running: "Running",
	succeeded: "Up to date",
	failed: "Failed",
};

// An instant uses the viewer's time zone, not the server's UTC display.
const timeFormat = new Intl.DateTimeFormat(undefined, {
	month: "short",
	day: "numeric",
	hour: "numeric",
	minute: "2-digit",
});

function at(seconds: number): string {
	return timeFormat.format(new Date(seconds * 1000));
}

function StateBadge({ state }: { state: string }) {
	return (
		<Badge
			variant={
				state === "running"
					? "default"
					: state === "queued"
						? "secondary"
						: "outline"
			}
			className={cn(state === "failed" && "bg-warning-bg text-warning-text")}
		>
			{stateLabels[state] ?? state}
		</Badge>
	);
}

/** What one Analysis reads and when it last ran. Analysis always reads all
 * saved bank evidence at one input revision, never a single resource. */
function analysisDetail(status: AnalysisStatus): string {
	const run = status.run;
	if (status.state === "queued")
		return `Waiting to read all saved evidence at revision ${status.currentRevision}`;
	if (status.state === "idle" || !run) return "No saved evidence to analyze";
	const scope = `All saved evidence at revision ${run.inputRevision}`;
	if (status.state === "running")
		return `${scope} · started ${at(run.startedAt)}`;
	return run.completedAt ? `${scope} · finished ${at(run.completedAt)}` : scope;
}

const changeLabels: Record<string, string> = {
	added: "New",
	"facts-changed": "Details changed",
	"amount-corrected": "Amount corrected",
	"pending-flipped": "Posted or pending changed",
	"void-flipped": "Voided or restored",
	deleted: "Removed",
};

/** Whether the findings read can answer for every listed transaction. */
type FindingsCoverage = "loading" | "unavailable" | "partial" | "complete";

function findingConclusion(finding: AnalysisFinding): string {
	const label =
		finding.kind === "bnpl"
			? `${findingLabel(finding)} · ${providerLabel(finding.provider)}`
			: finding.provider
				? `${finding.kind} · ${finding.provider}`
				: finding.kind;
	return finding.dismissed ? `${label} (hidden)` : label;
}

/** What this Analysis concluded about one changed transaction, or where it
 * is in reading it. Current findings of this type come first; a failed read
 * never shows retained findings, and "Nothing found" appears only when the
 * findings read covered every row. */
function conclusion(
	status: AnalysisStatus,
	findings: AnalysisFinding[],
	coverage: FindingsCoverage,
): string {
	if (coverage === "loading") return "Loading…";
	if (coverage === "unavailable") return "Conclusion unavailable";
	if (findings.length > 0) return findings.map(findingConclusion).join(", ");
	if (status.state === "queued") return "Waiting to be read";
	if (status.state === "running") return "Reading now";
	if (status.state === "failed") return "Not concluded";
	if (coverage === "partial") return "Conclusion unavailable";
	return "Nothing found";
}

function AnalysisChanges({ status }: { status: AnalysisStatus }) {
	const changes = status.changes;
	const items: AnalysisChange[] = changes?.items ?? [];
	const names = new Map(
		(useTransactionCatalog().data?.items ?? []).map((item) => [
			item.id,
			item.name,
		]),
	);
	const findings = useAnalysisFindings(items.map((item) => item.transactionId));
	const byTransaction = new Map<string, AnalysisFinding[]>();
	for (const finding of findings.data?.findings ?? []) {
		if (
			finding.analysisType !== status.type ||
			finding.status !== "active" ||
			finding.stale
		)
			continue;
		byTransaction.set(finding.transactionId, [
			...(byTransaction.get(finding.transactionId) ?? []),
			finding,
		]);
	}
	// One findings page answers for every row only when nothing follows it.
	const coverage: FindingsCoverage = findings.isPending
		? "loading"
		: findings.isError
			? "unavailable"
			: findings.data?.nextCursor
				? "partial"
				: "complete";
	if (!changes) return null;
	return (
		<div className="grid gap-2 pt-2">
			<p className="m-0 text-xs text-muted-foreground">
				Changes after revision {changes.afterRevision} through revision{" "}
				{changes.throughRevision}
				{changes.total > items.length
					? ` · newest ${items.length} of ${changes.total}`
					: ""}
			</p>
			{findings.isError && (
				<RetryAlert
					message="Conclusions could not be loaded."
					retryLabel="Retry conclusions"
					onRetry={() => void findings.refetch()}
				/>
			)}
			<ul
				aria-label={`${analysisLabels[status.type] ?? status.type} changes`}
				className="m-0 grid list-none gap-1 p-0 text-sm"
			>
				{items.map((change) => (
					<li
						key={change.transactionId}
						className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5"
					>
						<span className="min-w-0">
							{names.get(change.transactionId) ??
								(change.kind === "deleted"
									? "Removed transaction"
									: "Unnamed transaction")}
							<span className="text-muted-foreground">
								{" "}
								· {changeLabels[change.kind] ?? change.kind}
							</span>
						</span>
						<span className="text-xs text-muted-foreground">
							{conclusion(
								status,
								byTransaction.get(change.transactionId) ?? [],
								coverage,
							)}
						</span>
					</li>
				))}
			</ul>
		</div>
	);
}

function AnalysisItem({ status }: { status: AnalysisStatus }) {
	const [open, setOpen] = useState(false);
	const total = status.changes?.total ?? 0;
	const label = analysisLabels[status.type] ?? status.type;
	const problem = status.state === "failed" ? status.run?.problem : "";
	return (
		<Item
			variant="outline"
			role="listitem"
			aria-label={`${label} Analysis, ${stateLabels[status.state] ?? status.state}`}
			aria-busy={analysisIsActive(status)}
		>
			<ItemContent>
				<ItemTitle>{label}</ItemTitle>
				<ItemDescription>{analysisDetail(status)}</ItemDescription>
				{status.state === "failed" && (
					<p className="m-0 flex items-center gap-1.5 text-xs text-warning-text">
						<AlertCircle size={14} aria-hidden="true" />
						{problem ? `${problem}. ` : ""}Automatic retry pending. Account sync
						is unaffected.
					</p>
				)}
				{total > 0 && (
					<details
						className="text-sm"
						onToggle={(event) => setOpen(event.currentTarget.open)}
					>
						<summary className="cursor-pointer text-muted-foreground">
							{total === 1
								? "1 changed transaction"
								: `${total} changed transactions`}
						</summary>
						{open && <AnalysisChanges status={status} />}
					</details>
				)}
			</ItemContent>
			<ItemActions className="self-start">
				<StateBadge state={status.state} />
			</ItemActions>
		</Item>
	);
}

/** Live background work plus account notices that need a decision. */
export function InboxActivity() {
	const activity = useWorkspaceActivity();
	return (
		<div className="grid gap-6">
			<AccountClassificationNotices />
			<section aria-labelledby="activity-analysis" className="grid gap-3">
				<div>
					<h3 id="activity-analysis" className="m-0 text-base font-semibold">
						Analysis
					</h3>
					<p className="m-0 text-sm text-muted-foreground">
						Each Analysis reads your saved bank evidence after a sync or edit.
					</p>
				</div>
				{activity.analyses.isError ? (
					<RetryAlert
						icon
						message="Analysis status could not be loaded."
						retryLabel="Retry analysis status"
						onRetry={() => void activity.analyses.refetch()}
					/>
				) : activity.analyses.isPending ? (
					<p className="text-sm text-muted-foreground">
						Loading analysis status…
					</p>
				) : (
					<ItemGroup role="list" aria-label="Analysis status">
						{activity.statuses.map((status) => (
							<AnalysisItem key={status.type} status={status} />
						))}
					</ItemGroup>
				)}
			</section>
			<section aria-labelledby="activity-evaluations" className="grid gap-1">
				<h3 id="activity-evaluations" className="m-0 text-base font-semibold">
					Evaluations
				</h3>
				<p className="m-0 text-sm text-muted-foreground">
					Evaluations calculate with the projection while a page that shows them
					is open, and stop when you leave it. The spinner beside Inbox shows
					while one is calculating.
				</p>
			</section>
		</div>
	);
}
