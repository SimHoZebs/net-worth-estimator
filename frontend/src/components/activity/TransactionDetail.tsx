import { useInlineEditor } from "../editors/useInlineEditor.ts";
import { DiscardConfirm } from "../editors/EditorDialog.tsx";
import {
	ArrowDown,
	CalendarDays,
	Check,
	Clock3,
	Ellipsis,
	Eye,
	EyeOff,
	LockKeyhole,
	Repeat,
	Trash2,
	TriangleAlert,
	UsersRound,
	X,
	type LucideIcon,
} from "lucide-react";
import { useRef, useState, type FormEvent } from "react";
import {
	enabledToggleLabel,
	excludedBadgeLabel,
	scheduleTransaction,
	type AccountTransaction,
} from "../../domain/accountActivity.ts";
import { isManagedLoanSchedule } from "../../domain/accountDisplay.ts";
import { dateLabel, todayIso } from "../../domain/format.ts";
import {
	transactionDetailControlStyles,
	transactionDetailFieldStyles,
	transactionDetailLabelStyles,
	transactionDetailRowStackStyles,
	transactionDetailValueStyles,
} from "./activityStyles.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import {
	recurrenceFromScheduleLike,
	type Recurrence,
} from "../../domain/recurrence.ts";
import {
	visibleAccounts,
	type Account,
	type Transaction,
} from "../../domain/model.ts";
import { serverQueryClient } from "../../state/serverQuery.ts";
import { AccountIcon } from "../AccountIcon.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import {
	Card,
	CardContent,
	CardHeader,
	CardTitle,
} from "@/components/ui/card.tsx";
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import {
	DropdownMenu,
	DropdownMenuCheckboxItem,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu.tsx";
import {
	Sheet,
	SheetBody,
	SheetClose,
	SheetContent,
	SheetDescription,
	SheetHeader,
	SheetTitle,
} from "@/components/ui/sheet.tsx";
import { Button } from "@/components/ui/button.tsx";
import { EditorActionBar } from "../editors/EditorActionBar.tsx";

import { Field, FieldError, FieldLabel } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import { TransactionDateModal } from "./TransactionDateModal.tsx";
import {
	MoreOptions,
	ScheduleCapsule,
	canClaimOccurrence,
	draftFromTransaction,
	type TransactionDraft,
} from "./TransactionDetailSchedule.tsx";
import {
	amendSchedule,
	amendTransaction,
	claimOccurrence,
	deleteSchedule,
	deleteTransaction,
	endScheduleWithTransaction,
	mergeHold as mergeHoldRequest,
	releaseOccurrence,
	rescheduleSchedule,
	scheduleFromTransaction,
} from "@/api/generated/endpoints.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import type { SettleCandidateRow } from "@/api/generated/model/settleCandidateRow.ts";
import type { TransactionAmountResolution } from "@/api/generated/model/transactionAmountResolution.ts";
import {
	getScheduleList,
	refreshTransactions,
	schedulesOptions,
} from "../../state/workspaceResources.ts";
import {
	claimUpdate,
	detailTransactionValues,
	detailScheduleValues,
	transactionUpdate,
	scheduleUpdate,
} from "../editors/transactionBodies.ts";
import { RecurrenceFields } from "../editors/RecurrenceFields.tsx";
import { ReceiptPanel } from "../receipts/ReceiptPanel.tsx";
import { TransactionAnalysisPanel } from "../analysis/TransactionAnalysis.tsx";
import { TransferLinkSection } from "./TransferLinkSection.tsx";
import { AppliedStatementPayment } from "./AppliedStatementPayment.tsx";
import { useStatementPaymentReview } from "./useStatementPaymentReview.ts";
import { ScheduleHistory } from "./ScheduleHistory.tsx";
import { TransactionSharing } from "./TransactionSharing.tsx";
import {
	buildInsightSuggestions,
	TransactionInsightsPanel,
	TransactionInsightsTrigger,
	type TransactionInsightsMergeResult,
} from "./TransactionInsights.tsx";
import { useAnalysisFindings } from "../../state/analyses.ts";
import {
	useSavedAccounts,
	useSavedSchedules,
	useSavedScheduleTransactions,
	useSavedStartDate,
	useSavedTransactions,
} from "../../state/savedState.ts";
import { useUserReadOnly } from "../../state/useUserScope.ts";
import { useSharingGrants } from "../../state/sharing.ts";
import { useSettleCandidates } from "../../state/settleCandidates.ts";
import { useClaimOccurrenceOptions } from "../../state/scheduleOccurrences.ts";

type AccountRef = Pick<
	Account,
	"id" | "kind" | "color" | "name" | "recognizedBusinessKey" | "display"
>;

const EMPTY_SETTLE_CANDIDATES: SettleCandidateRow[] = [];
const EMPTY_TRANSACTIONS: Transaction[] = [];

function accountFor(
	accounts: AccountRef[],
	id: string | null,
): AccountRef | null {
	if (!id) return null;
	return accounts.find((account) => account.id === id) ?? null;
}

function associatedAccountLabel({
	fromAccount,
	toAccount,
	transaction,
}: {
	fromAccount: AccountRef | null;
	toAccount: AccountRef | null;
	transaction: AccountTransaction;
}): string {
	const fromFallback =
		transaction.from && transaction.from !== "External income"
			? transaction.from
			: null;
	const toFallback =
		transaction.to && transaction.to !== "External spending"
			? transaction.to
			: null;
	const names = [
		fromAccount?.name ?? fromFallback,
		toAccount?.name ?? toFallback,
	].filter((name): name is string => Boolean(name));
	const unique = [...new Set(names)];
	return unique.join(" → ");
}
function ReadOnlyNotice({
	savedTransaction,
	appReadOnly,
}: {
	savedTransaction: Transaction;
	appReadOnly?: boolean;
}) {
	// Void holds carry a notice because the hold vanished without a posted
	// charge. The row is editable and can be restored.
	if (!savedTransaction.void) return null;
	return (
		<Alert className="my-4">
			<LockKeyhole size={18} className="mt-px" aria-hidden="true" />
			<AlertDescription>
				This hold vanished without a posted charge. You can edit it or restore
				it as a settled record.
				{!appReadOnly &&
					" If it posted after all, pick the posted charge below and remove this record."}
			</AlertDescription>
		</Alert>
	);
}
function readOnlyReasonFor(
	savedTransaction: Transaction,
	accounts: AccountRef[],
): string | undefined {
	// Rows carry no per-row read-only state. A calculated amount locks its
	// own field, and a grouped loan's interest or payment schedule locks
	// the whole detail: it is managed through the loan form.
	return savedTransaction.amountKnown === false &&
		savedTransaction.kind !== "schedule"
		? "This amount is calculated each time. See the transaction list for the resolved amounts."
		: isManagedLoanSchedule(savedTransaction.id, accounts)
			? "Read-only."
			: undefined;
}

function useTransactionEdit({
	savedTransaction,
	accounts,
	readOnly: readOnlyProp,
	onClose,
	scheduleRecurrence,
	storedRecurrence: storedScheduleRecurrence,
	storedScheduleAmount,
}: {
	savedTransaction: Transaction;
	accounts: AccountRef[];
	readOnly?: boolean;
	onClose: () => void;
	scheduleRecurrence: Recurrence | null;
	storedRecurrence?: Recurrence;
	storedScheduleAmount?: TransactionAmountResolution | null;
}) {
	// Standard form state: every permitted field stays editable and the
	// footer Save commits. activeField only feeds the locked-row
	// claim-only permission gate below, never UI activation.
	const rowReason = readOnlyReasonFor(savedTransaction, accounts);
	const readOnlyReason = readOnlyProp ? "Read-only." : rowReason;
	const claimEditable = canClaimOccurrence(savedTransaction);
	const editor = useInlineEditor<TransactionDraft>({
		key: savedTransaction.id,
		source: draftFromTransaction(
			savedTransaction,
			scheduleRecurrence,
			storedScheduleAmount,
		),
		conflictMessage:
			"This transaction changed during your edit. Discard your edits and try again.",
		onClose,
		canUpdate: (patch, field) => {
			if (
				savedTransaction.amountKnown === false &&
				(field === "amount" || "annualIncrease" in patch)
			)
				return false;
			if (readOnlyReason) {
				// Locked rows are read-only except for the occurrence claim on
				// pending bank rows. Any other schedule patch stays blocked.
				if (!claimEditable || field !== "schedule") return false;
				const keys = Object.keys(patch);
				if (
					keys.length === 0 ||
					!keys.every(
						(key) => key === "claimScheduleId" || key === "claimOccurrenceDate",
					)
				)
					return false;
			}
			return true;
		},
	});
	const {
		draft,
		activeField,
		error,
		setError,
		saving,
		setSaving,
		formId,
		confirmCancel,
		dismissConfirm,
		requestClose,
		discardAndClose,
		conflictError,
		reset: exitEdit,
		update: updateDraft,
	} = editor;
	const submit = async (event: FormEvent<HTMLFormElement>) => {
		event.preventDefault();
		const claimOnlySave =
			Boolean(readOnlyReason) && claimEditable && activeField === "schedule";
		if ((readOnlyReason && !claimOnlySave) || saving) return;
		if (conflictError()) return;
		// The server decides saveability: its rejection message (with the
		// rule code) surfaces inline while the form keeps its values.
		let rejection: string | null = null;
		const finish = (ok: boolean, failureMessage: string) => {
			setSaving(false);
			// Keep failed form values; return to the underlying view only
			// after confirmed save.
			if (ok) onClose();
			else
				setError(
					rejection ??
						`${failureMessage} Review the workspace notice and try again.`,
				);
		};
		setSaving(true);
		setError(null);
		if (savedTransaction.kind === "schedule") {
			if (draft.recurrence === null) {
				setSaving(false);
				setError(
					"The saved schedule could not be loaded. Close and try again.",
				);
				return;
			}
			const values = detailScheduleValues({
				draft: { ...draft, recurrence: draft.recurrence },
			});
			if (values instanceof Error) {
				setSaving(false);
				setError(values.message);
				return;
			}
			const storedRecurrence = storedScheduleRecurrence;
			if (storedRecurrence === undefined) {
				// A recurrence edit needs the stored value to tell an
				// untouched choice from a changed one; refuse instead of
				// saving a blind update the server would ignore.
				setSaving(false);
				setError(
					"The saved schedule could not be loaded. Close and try again.",
				);
				return;
			}
			const schedule = scheduleUpdate({
				baseline: savedTransaction,
				values,
				storedRecurrence,
				storedAmount: storedScheduleAmount ?? null,
			});
			const ok = await performSave({
				call: async () => {
					if (Object.keys(schedule.amend).length) {
						const amended = await amendSchedule(
							savedTransaction.id,
							schedule.amend,
						);
						if (amended.data.saved === false) return amended;
					}
					if (Object.keys(schedule.reschedule).length) {
						return rescheduleSchedule(savedTransaction.id, schedule.reschedule);
					}
					return { data: { saved: true, issues: [] } };
				},
				refresh: refreshTransactions,
				failureMessage: "The schedule could not be saved.",
				onRejected: (message) => {
					rejection = message;
				},
				suppressToast: true,
			});
			finish(ok, "The schedule could not be saved.");
			return;
		}
		const values = detailTransactionValues({ draft, item: savedTransaction });
		if (values instanceof Error) {
			setSaving(false);
			setError(values.message);
			return;
		}
		const claimChanged =
			(values.claimScheduleId ?? null) !== savedTransaction.claimScheduleId ||
			(values.claimOccurrenceDate ?? null) !==
				savedTransaction.claimOccurrenceDate;
		const ok = await performSave({
			call: async () => {
				const patch = transactionUpdate({ baseline: savedTransaction, values });
				if (Object.keys(patch).length) {
					const amended = await amendTransaction(savedTransaction.id, patch);
					if (amended.data.saved === false) return amended;
				}
				if (claimChanged) {
					if (values.claimScheduleId && values.claimOccurrenceDate) {
						return claimOccurrence(
							savedTransaction.id,
							claimUpdate(values.claimScheduleId, values.claimOccurrenceDate),
						);
					}
					return releaseOccurrence(savedTransaction.id);
				}
				return { data: { saved: true, issues: [] } };
			},
			refresh: refreshTransactions,
			failureMessage: "The transaction could not be saved.",
			onRejected: (message) => {
				rejection = message;
			},
			suppressToast: true,
		});
		finish(ok, "The transaction could not be saved.");
	};
	// Footer Save stays disabled until there are changes, the save
	// finishes, or the row permits it. Locked claimable rows save
	// schedule-claim edits while locked.
	const saveBlocked =
		saving ||
		(savedTransaction.kind === "schedule" &&
			storedScheduleRecurrence === undefined) ||
		(Boolean(readOnlyReason) && !(claimEditable && activeField === "schedule"));
	return {
		draft,
		updateDraft,
		confirmCancel,
		setConfirmCancel: dismissConfirm,
		error,
		formId,
		dirty: editor.dirty,
		saveBlocked,
		requestClose,
		submit,
		exitEdit,
		readOnlyReason,
		discardAndClose,
		saving,
	};
}

/**
 * Authoritative schedule-existence check for recurring retries. The cache
 * may be stale after a saved-but-refresh-failed attempt, so a cache miss
 * falls back to one server read before any create. The start action is
 * atomic: the transaction and its first occurrence claim land together.
 */
async function scheduleExistsAuthoritative(
	scheduleId: string,
): Promise<boolean> {
	const cached = serverQueryClient().getQueryData(
		schedulesOptions(getUserScope()).queryKey,
	) as { schedules?: { id: string }[] } | undefined;
	if (cached?.schedules?.some((schedule) => schedule.id === scheduleId))
		return true;
	try {
		const fresh = await serverQueryClient().fetchQuery(
			schedulesOptions(getUserScope()),
		);
		return fresh.schedules.some((schedule) => schedule.id === scheduleId);
	} catch {
		return false;
	}
}

function useMakeRecurring({
	savedTransaction,
	locked,
	onDone,
}: {
	savedTransaction: Transaction;
	locked: boolean;
	onDone: () => void;
}) {
	const [error, setError] = useState<string | null>(null);
	const [saving, setSaving] = useState(false);
	// Pinned retry identity: a saved-but-refresh-failed attempt already
	// recorded the occurrence claim with the schedule. Retrying reuses the
	// same identity and verifies it before creating anything.
	const attemptRef = useRef<{ scheduleId: string } | null>(null);
	const canClaimPending = canClaimOccurrence(savedTransaction);
	const available =
		savedTransaction.kind === "transaction" &&
		!savedTransaction.claimScheduleId &&
		(!locked || canClaimPending);
	const mark = async (recurrence: Recurrence) => {
		if (saving) return;
		const scheduleId = attemptRef.current?.scheduleId ?? crypto.randomUUID();
		attemptRef.current = { scheduleId };
		const scope = getUserScope();
		setSaving(true);
		setError(null);
		if (await scheduleExistsAuthoritative(scheduleId)) {
			setSaving(false);
			attemptRef.current = null;
			onDone();
			return;
		}
		let rejection: string | null = null;
		const ok = await performSave({
			call: () =>
				scheduleFromTransaction(savedTransaction.id, {
					id: scheduleId,
					startDate: savedTransaction.startDate,
					recurrence,
				}),
			refresh: refreshTransactions,
			failureMessage: "The recurring schedule could not be created.",
			onRejected: (message) => {
				rejection = message;
			},
		});
		setSaving(false);
		if (getUserScope() !== scope) {
			setError("The signed-in user changed. Close and review before retrying.");
			return;
		}
		if (ok) {
			attemptRef.current = null;
			onDone();
		} else
			setError(
				rejection ??
					"The recurring schedule could not be created. Review the workspace notice and try again.",
			);
	};
	return {
		available,
		marking: saving,
		error,
		clearError: () => setError(null),
		mark,
	};
}

function fromAccountOptions(accounts: Account[]): Account[] {
	return visibleAccounts(accounts).filter((account) => account.kind !== "debt");
}

/**
 * Read-friendly view of one projected or recorded occurrence. Clicking a
 * value turns the same blocks into controls in place: the dialog, the
 * header, and the layout never move. Save/Discard appear once editing.
 */
/** Existing rows from the workspace editor: resolve display inputs here. */
export function ExistingTransactionDetail({
	item,
	onClose,
}: {
	item: Transaction;
	onClose: () => void;
}) {
	const accounts = useSavedAccounts() ?? [];
	const startDate = useSavedStartDate();
	const readOnly = useUserReadOnly();
	return (
		<TransactionDetail
			key={item.id}
			transaction={scheduleTransaction({
				transaction: item,
				accounts,
				startDate: startDate ?? todayIso(),
			})}
			savedTransaction={item}
			accounts={accounts}
			readOnly={readOnly}
			onClose={onClose}
		/>
	);
}

export function TransactionDetail({
	transaction,
	savedTransaction,
	accounts,
	readOnly,
	claimScheduleName,
	shortfallLabel,
	onClose,
}: {
	transaction: AccountTransaction;
	savedTransaction: Transaction;
	accounts: AccountRef[];
	readOnly?: boolean;
	claimScheduleName?: string | null;
	shortfallLabel?: string;
	onClose: () => void;
}) {
	const kind =
		transaction.flow === "transfer"
			? ("transfer" as const)
			: transaction.direction;
	// Cadence of the schedule this row displays, read from the schedules
	// endpoint. The editor follows the stored cadence; only a schedule
	// carries one.
	const savedRules = useSavedSchedules();
	const modelRevision = getScheduleList(getUserScope())?.revision;
	const rawSchedules = savedRules ?? undefined;
	const rawSchedule =
		savedTransaction.kind === "schedule"
			? rawSchedules?.find((rule) => rule.id === savedTransaction.id)
			: undefined;
	const storedRecurrence = rawSchedule
		? (recurrenceFromScheduleLike(rawSchedule) ?? undefined)
		: undefined;
	const managedLoanSchedule = isManagedLoanSchedule(
		savedTransaction.id,
		accounts,
	);
	const edit = useTransactionEdit({
		savedTransaction,
		accounts,
		readOnly,
		onClose,
		scheduleRecurrence: storedRecurrence ?? null,
		storedScheduleAmount: rawSchedule?.amount ?? null,
		storedRecurrence,
	});
	const [confirmingDelete, setConfirmingDelete] = useState(false);
	const [confirmingRecurring, setConfirmingRecurring] = useState(false);
	const [recurringIntervalValid, setRecurringIntervalValid] = useState(true);
	const [recurringRecurrence, setRecurringRecurrence] = useState<Recurrence>({
		unit: "month",
		interval: 1,
		monthlyMode: "byDate",
	});
	const [confirmingEndSchedule, setConfirmingEndSchedule] = useState(false);
	const [endingSchedule, setEndingSchedule] = useState(false);
	const [endScheduleDate, setEndScheduleDate] = useState(
		savedTransaction.startDate,
	);
	const [endScheduleError, setEndScheduleError] = useState<string | null>(null);
	const [deleting, setDeleting] = useState(false);
	const [deleteError, setDeleteError] = useState<string | null>(null);
	const once = savedTransaction.kind === "transaction";
	const canEdit = !edit.readOnlyReason;
	// Settled and pending bank rows are editable and removable through the
	// UI: removing one suppresses its bank ids, so the feed will not
	// re-import it.
	const canDelete = canEdit;
	const [datesOpen, setDatesOpen] = useState(false);
	const recurring = useMakeRecurring({
		savedTransaction,
		locked: !canEdit,
		onDone: onClose,
	});
	// Claim targets and related-rule lookups use only canonical saved rows.
	// Dependent controls stay gated until both row sources have loaded.
	const savedTransactions = useSavedTransactions();
	const scheduleTransactions = useSavedScheduleTransactions();
	const canonicalTransactions = savedTransactions ?? EMPTY_TRANSACTIONS;
	const transactionsLoaded =
		savedTransactions !== null && scheduleTransactions !== null;
	// Claim targets and void candidates span both row kinds; rules arrive
	// mapped once at the row-query boundary.
	const rows = [...canonicalTransactions, ...(scheduleTransactions ?? [])];
	const byId = new Map(rows.map((row) => [row.id, row]));
	const allTransactions = [...byId.values()];
	// Claim candidates come from the server occurrence list for the selected
	// schedule, closest to the day the transaction actually happened first.
	// The row's own saved claim always stays listed.
	const postedRef = savedTransaction.postedDate ?? savedTransaction.startDate;
	const occurrenceOptions = useClaimOccurrenceOptions({
		scheduleId: edit.draft.claimScheduleId || null,
		happenedDay: postedRef,
		currentTransactionId: savedTransaction.id,
		selectedDate: edit.draft.claimOccurrenceDate || null,
	});
	// Any bank hold fetches candidates; the server owns eligibility and
	// answers an empty list for pending holds that convert on their own,
	// so the picker stays hidden for those without a browser recheck.
	const settleCandidates = useSettleCandidates(
		savedTransaction.id,
		savedTransaction.void || savedTransaction.pending === true,
		modelRevision,
	);
	const settleCandidateRows =
		settleCandidates.data?.candidates ?? EMPTY_SETTLE_CANDIDATES;
	const showShortfall = transaction.shortfall > 0.01;
	// The badge names what is turned off: account for a transaction,
	// projections for a schedule. Pending and void rows are lifecycle
	// states, never exclusions.
	const excludedLabel = excludedBadgeLabel(savedTransaction);
	const showExcluded = excludedLabel !== null;
	// Display the posted date even when it matches the occurred date.
	const hasPostedDate = edit.draft.postedDate !== "";
	const fromAccount = accountFor(accounts, edit.draft.fromId || null);
	const toAccount = accountFor(accounts, edit.draft.toId || null);
	const accountNameById = new Map(
		accounts.map((account) => [account.id, account.name]),
	);
	const fromAccountLabel = (value: string | null): string => {
		if (!value) return "External income";
		return accountNameById.get(value) ?? "Unknown account";
	};
	const toAccountLabel = (value: string | null): string => {
		if (!value) return "External spending";
		return accountNameById.get(value) ?? "Unknown account";
	};
	const showExceptionalBadges =
		transaction.void ||
		transaction.pending ||
		showExcluded ||
		showShortfall ||
		savedTransaction.amountKnown === false;
	// Transfer details already state the route with labeled account rows.
	// Other flows still name the single account in its own labeled row because
	// nothing else does.
	const accountRoute =
		kind === "transfer"
			? ""
			: associatedAccountLabel({ fromAccount, toAccount, transaction });
	// Formula-driven rules without a resolved figure carry no amount to show:
	// the Calculated badge says it all. Real zero-amount occurrences always
	// carry a requested figure or shortfall, so they still render.
	const showAmount =
		savedTransaction.amountKnown ||
		transaction.amount !== 0 ||
		transaction.requested !== 0;
	const finishRemoval = async (
		refresh: () => Promise<void>,
		failureMessage: string,
	) => {
		if (deleting) return;
		setDeleting(true);
		setDeleteError(null);
		const ok = await performSave({
			call: () =>
				savedTransaction.kind === "transaction"
					? deleteTransaction(savedTransaction.id)
					: deleteSchedule(savedTransaction.id),
			refresh,
			failureMessage,
		});
		setDeleting(false);
		if (ok) onClose();
		else setDeleteError(failureMessage);
	};
	const removeTransaction = () =>
		finishRemoval(
			refreshTransactions,
			savedTransaction.kind === "schedule"
				? "The schedule could not be removed."
				: "The transaction could not be removed.",
		);
	// Ending a schedule records one real transaction and removes the
	// schedule. The server copies the schedule's amount and accounts; only
	// the day it actually happened is new input.
	const endSchedule = async () => {
		if (endingSchedule) return;
		if (!endScheduleDate) {
			setEndScheduleError("Choose the transaction date.");
			return;
		}
		setEndingSchedule(true);
		setEndScheduleError(null);
		const ok = await performSave({
			call: () =>
				endScheduleWithTransaction(savedTransaction.id, {
					date: endScheduleDate,
				}),
			refresh: refreshTransactions,
			failureMessage: "The schedule could not be ended.",
		});
		setEndingSchedule(false);
		if (ok) onClose();
		else setEndScheduleError("The schedule could not be ended.");
	};
	// A hold's suggestion merges it into the posted charge in one server
	// save. The posted charge keeps its amount and date; an occurrence
	// recorded on the hold moves to it when the charge records none, and
	// a competing claim rejects the save with its reason here.
	const mergeHold = async (
		candidateId: string,
	): Promise<TransactionInsightsMergeResult> => {
		if (deleting || readOnly) return { ok: false };
		const candidate = settleCandidateRows.find(
			(row) => row.transactionId === candidateId,
		);
		if (!candidate) return { ok: false };
		setDeleting(true);
		setDeleteError(null);
		let rejection: string | null = null;
		const ok = await performSave({
			call: () =>
				mergeHoldRequest(savedTransaction.id, {
					postedTransactionId: candidateId,
				}),
			refresh: refreshTransactions,
			failureMessage: "The vanished hold could not be removed.",
			onRejected: (message) => {
				rejection = message;
			},
		});
		setDeleting(false);
		if (ok) {
			onClose();
			return { ok: true };
		}
		// The inline error shows the server's rejection reason verbatim;
		// retrying cannot fix a rejection, so no "Try again" is added.
		return { ok: false, error: rejection };
	};
	const fullAccounts = accounts as Account[];
	const [historySelection, setHistorySelection] = useState<Transaction | null>(
		null,
	);
	const [insightsOpen, setInsightsOpen] = useState(false);
	// Sharing lives in its own sheet above the detail, mirroring the
	// suggestions sheet: the footer status reports the state and opens it.
	const [sharingOpen, setSharingOpen] = useState(false);
	const findingsQuery = useAnalysisFindings(once ? [savedTransaction.id] : []);
	const grantsQuery = useSharingGrants();
	const insightNames = new Map(
		allTransactions.map((row) => [row.id, row.name]),
	);
	const statementReview = useStatementPaymentReview(
		savedTransaction.id,
		once && !savedTransaction.pending && !savedTransaction.void,
		Boolean(readOnly),
		accounts,
	);
	const statementSuggestion = statementReview.suggestion;
	const insightSuggestions = once
		? buildInsightSuggestions({
				findings: findingsQuery.data?.findings ?? [],
				transactionId: savedTransaction.id,
				holdRow: savedTransaction,
				candidates: settleCandidateRows,
				statementMatches: statementSuggestion ? [statementSuggestion] : [],
			})
		: [];
	// A hold's merge suggestion stays actionable for the owner: only the
	// app-level read-only gate blocks a void hold. A managed loan schedule
	// locks insights with the rest of the detail.
	const insightReadOnly = savedTransaction.void
		? Boolean(readOnly)
		: Boolean(readOnly) || managedLoanSchedule;
	const sharedIntents = (grantsQuery.data ?? []).filter(
		(grant) => grant.transactionId === savedTransaction.id,
	);
	const sharedCount = sharedIntents.filter(
		(intent) => intent.intent === "shared",
	).length;
	const sharingLabel =
		sharedCount > 0
			? `Shared · ${sharedCount}`
			: sharedIntents.length > 0
				? "Hidden"
				: "Private";
	const scheduleSectionRef = useRef<HTMLDivElement | null>(null);
	const scheduleControlRef = useRef<HTMLInputElement | null>(null);
	// Opening focuses the sheet container itself, mirroring Base UI's touch
	// behavior, so the Name input is not autofocused with its text selected.
	const sheetPopupRef = useRef<HTMLDivElement | null>(null);
	const scrollToSchedule = () => {
		scheduleSectionRef.current?.scrollIntoView({ block: "start" });
		scheduleControlRef.current?.focus();
	};
	type DetailMenuItem = {
		id: string;
		label: string;
		icon?: LucideIcon;
		onSelect: () => void;
		checked?: boolean;
		tone?: "default" | "danger";
		disabled?: boolean;
	};
	const menuItems: DetailMenuItem[] = [];
	if (canEdit) {
		menuItems.push({
			id: "toggle-enabled",
			label: enabledToggleLabel(savedTransaction.kind, edit.draft.enabled),
			icon: edit.draft.enabled ? EyeOff : Eye,
			checked: edit.draft.enabled,
			onSelect: () =>
				edit.updateDraft({ enabled: !edit.draft.enabled }, "schedule"),
		});
	}
	if (recurring.available) {
		menuItems.push({
			id: "make-recurring",
			label: recurring.marking ? "Creating…" : "Make recurring",
			icon: Repeat,
			disabled: recurring.marking,
			onSelect: () => {
				setRecurringRecurrence({
					unit: "month",
					interval: 1,
					monthlyMode: "byDate",
				});
				setRecurringIntervalValid(true);
				recurring.clearError();
				setConfirmingRecurring(true);
			},
		});
	}
	if (canEdit && savedTransaction.kind === "schedule") {
		menuItems.push({
			id: "end-schedule",
			label: "End schedule with this transaction",
			icon: Check,
			onSelect: () => {
				setEndScheduleError(null);
				setConfirmingEndSchedule(true);
			},
		});
	}
	if (canDelete) {
		menuItems.push({
			id: "delete",
			label:
				savedTransaction.kind === "schedule"
					? "Delete schedule"
					: "Delete transaction",
			icon: Trash2,
			tone: "danger",
			onSelect: () => {
				setDeleteError(null);
				setConfirmingDelete(true);
			},
		});
	}
	const saveError = [edit.error].filter(Boolean).join(" ");
	// The linked rule may be a fresh draft choice, stale, or read-only and
	// absent from the live list. Resolve its display name once for the claim
	// control's stale option, including a saved name from the caller.
	const linkedScheduleId =
		edit.draft.claimScheduleId || savedTransaction.claimScheduleId;
	const linkedScheduleName = linkedScheduleId
		? (allTransactions.find((item) => item.id === linkedScheduleId)?.name ??
			claimScheduleName)
		: null;
	// Both dates are edited together in the existing modal. Each trigger is
	// named by its own visible row label plus value, so equal dates still
	// produce distinct accessible names.
	const dateRow = (label: string, value: string, id: string, muted = false) => (
		<div data-detail-row className={transactionDetailFieldStyles}>
			<span id={`${id}-label`} className={transactionDetailLabelStyles}>
				{label}
			</span>
			{canEdit ? (
				<Button
					type="button"
					variant="outline"
					id={id}
					aria-labelledby={`${id}-label ${id}-value`}
					className={`${transactionDetailControlStyles} w-full min-w-0 justify-start whitespace-normal font-normal text-left`}
					onClick={() => setDatesOpen(true)}
				>
					<span id={`${id}-value`} className="min-w-0 flex-1 break-words">
						{value}
					</span>
					<CalendarDays
						size={16}
						className="text-muted-foreground"
						aria-hidden="true"
					/>
				</Button>
			) : (
				<span
					id={`${id}-value`}
					className={`${transactionDetailValueStyles}${muted ? " text-muted-foreground" : ""}`}
				>
					{value}
				</span>
			)}
		</div>
	);
	return (
		<Sheet
			open
			onOpenChange={(open) => {
				if (!open && edit.requestClose()) onClose();
			}}
		>
			<SheetContent
				side="right"
				showCloseButton={false}
				ref={sheetPopupRef}
				initialFocus={sheetPopupRef}
			>
				<SheetHeader className="pr-4">
					<SheetTitle className="sr-only">
						{savedTransaction.kind === "schedule"
							? "Schedule details"
							: "Transaction details"}
					</SheetTitle>
					<div className="flex min-w-0 items-center justify-between gap-2">
						<Input
							id={`${edit.formId}-name`}
							aria-label="Name"
							name="name"
							type="text"
							inputMode="text"
							enterKeyHint="done"
							autoComplete="off"
							required
							maxLength={100}
							value={edit.draft.name}
							onChange={(event) =>
								edit.updateDraft({ name: event.target.value }, "name")
							}
							readOnly={!canEdit || edit.saving}
							form={edit.formId}
							className="min-w-0 flex-1 text-lg font-semibold max-sm:min-h-11"
						/>
						<div className="flex flex-none items-center gap-1">
							{menuItems.length > 0 && (
								<DropdownMenu>
									<DropdownMenuTrigger
										render={
											<Button
												variant="ghost"
												size="icon"
												aria-label="More options"
											>
												<Ellipsis aria-hidden="true" />
											</Button>
										}
									/>
									<DropdownMenuContent
										align="end"
										aria-label={
											savedTransaction.kind === "schedule"
												? "Schedule actions"
												: "Transaction actions"
										}
									>
										{menuItems.map((item) => {
											const Icon = item.icon;
											const label = (
												<>
													{Icon && <Icon size={14} aria-hidden="true" />}
													<span>{item.label}</span>
												</>
											);
											return item.checked === undefined ? (
												<DropdownMenuItem
													key={item.id}
													disabled={item.disabled}
													variant={
														item.tone === "danger" ? "destructive" : "default"
													}
													onClick={() => item.onSelect()}
												>
													{label}
												</DropdownMenuItem>
											) : (
												<DropdownMenuCheckboxItem
													key={item.id}
													checked={item.checked}
													disabled={item.disabled}
													onCheckedChange={() => item.onSelect()}
												>
													{label}
												</DropdownMenuCheckboxItem>
											);
										})}
									</DropdownMenuContent>
								</DropdownMenu>
							)}
							<SheetClose render={<Button variant="ghost" size="icon" />}>
								<X aria-hidden="true" />
								<span className="sr-only">Close</span>
							</SheetClose>
						</div>
					</div>
					<SheetDescription className="sr-only">
						{savedTransaction.kind === "schedule"
							? "Recurring schedule details"
							: "Transaction details"}
					</SheetDescription>
				</SheetHeader>
				<SheetBody>
					<form id={edit.formId} onSubmit={(event) => void edit.submit(event)}>
						<div className={`${transactionDetailRowStackStyles} pt-1 pb-3`}>
							<div className={transactionDetailRowStackStyles}>
								{showAmount && (
									<Field
										data-detail-row
										orientation="horizontal"
										className={transactionDetailFieldStyles}
									>
										<FieldLabel
											htmlFor={`${edit.formId}-amount`}
											className={transactionDetailLabelStyles}
										>
											Amount
										</FieldLabel>
										<Input
											id={`${edit.formId}-amount`}
											name="amount"
											type="number"
											required
											min="0"
											max="10000000000"
											step="0.01"
											value={
												savedTransaction.amountKnown
													? edit.draft.amount
													: String(transaction.amount)
											}
											onChange={(event) =>
												edit.updateDraft(
													{ amount: event.target.value },
													"amount",
												)
											}
											readOnly={
												!canEdit || savedTransaction.amountKnown === false
											}
											className={`tabular-nums ${transactionDetailControlStyles}`}
										/>
									</Field>
								)}
								<div className={transactionDetailRowStackStyles}>
									{showExceptionalBadges && (
										<div className="flex min-w-0 flex-wrap items-center gap-2">
											{transaction.void ? (
												<Badge variant="secondary">
													Did not post
													<span className="sr-only">
														bank hold that did not post
													</span>
												</Badge>
											) : transaction.pending ? (
												<Badge variant="secondary">
													<Clock3 size={10} aria-hidden="true" />
													Pending
												</Badge>
											) : null}
											{showExcluded && (
												<Badge variant="warning">{excludedLabel}</Badge>
											)}
											{showShortfall && (
												<Badge variant="warning">
													<TriangleAlert size={10} aria-hidden="true" />
													{shortfallLabel ?? "Shortfall"}
												</Badge>
											)}
											{savedTransaction.amountKnown === false && (
												<Badge variant="secondary">Calculated</Badge>
											)}
										</div>
									)}
									{accountRoute && (
										<div
											data-detail-row
											className={transactionDetailFieldStyles}
										>
											<span className={transactionDetailLabelStyles}>
												Account
											</span>
											<span
												title={accountRoute}
												className={transactionDetailValueStyles}
											>
												{accountRoute}
											</span>
										</div>
									)}
								</div>
							</div>
							{(once || transaction.pending || hasPostedDate) && (
								<div className={transactionDetailRowStackStyles}>
									{once &&
										dateRow(
											"Occurred",
											dateLabel(edit.draft.startDate, true),
											`${edit.formId}-date`,
										)}
									{(transaction.pending || hasPostedDate) &&
										dateRow(
											"Posted",
											hasPostedDate
												? dateLabel(edit.draft.postedDate, true)
												: "Not yet posted",
											`${edit.formId}-posted`,
											!hasPostedDate,
										)}
								</div>
							)}
						</div>
						{kind === "transfer" && (
							<Card size="sm" className="mt-5">
								<CardHeader>
									<CardTitle>Transfer details</CardTitle>
								</CardHeader>
								<CardContent className="flex flex-col gap-3">
									<Field
										data-detail-row
										orientation="horizontal"
										className={transactionDetailFieldStyles}
									>
										<FieldLabel
											htmlFor={`${edit.formId}-from`}
											className={transactionDetailLabelStyles}
										>
											From account
										</FieldLabel>
										<Select
											value={edit.draft.fromId}
											disabled={!canEdit}
											onValueChange={(value) => {
												if (value !== null)
													edit.updateDraft({ fromId: value }, "from");
											}}
										>
											<SelectTrigger
												id={`${edit.formId}-from`}
												aria-label="From"
												className={`${transactionDetailControlStyles} w-full min-w-0`}
											>
												<SelectValue placeholder="External income">
													{(value: string | null) => fromAccountLabel(value)}
												</SelectValue>
											</SelectTrigger>
											<SelectContent>
												<SelectItem value="">External income</SelectItem>
												{fromAccountOptions(fullAccounts).map((account) => (
													<SelectItem key={account.id} value={account.id}>
														<AccountIcon account={account} size="sm" />
														<span className="min-w-0 flex-1">
															{account.name}
														</span>
													</SelectItem>
												))}
											</SelectContent>
										</Select>
									</Field>
									<div
										className="flex items-center gap-3 text-muted-foreground"
										aria-hidden="true"
									>
										<ArrowDown size={16} />
									</div>
									<Field
										data-detail-row
										orientation="horizontal"
										className={transactionDetailFieldStyles}
									>
										<FieldLabel
											htmlFor={`${edit.formId}-to`}
											className={transactionDetailLabelStyles}
										>
											To account
										</FieldLabel>
										<Select
											value={edit.draft.toId}
											disabled={!canEdit}
											onValueChange={(value) => {
												if (value !== null)
													edit.updateDraft({ toId: value }, "to");
											}}
										>
											<SelectTrigger
												id={`${edit.formId}-to`}
												aria-label="To"
												className={`${transactionDetailControlStyles} w-full min-w-0`}
											>
												<SelectValue placeholder="External spending">
													{(value: string | null) => toAccountLabel(value)}
												</SelectValue>
											</SelectTrigger>
											<SelectContent>
												<SelectItem value="">External spending</SelectItem>
												{visibleAccounts(fullAccounts).map((account) => (
													<SelectItem key={account.id} value={account.id}>
														<AccountIcon account={account} size="sm" />
														<span className="min-w-0 flex-1">
															{account.name}
														</span>
													</SelectItem>
												))}
											</SelectContent>
										</Select>
									</Field>
								</CardContent>
							</Card>
						)}
						{once && (
							<TransferLinkSection
								transactionId={savedTransaction.id}
								readOnly={readOnly}
							/>
						)}
						{statementReview.current && (
							<AppliedStatementPayment
								current={statementReview.current}
								readOnly={Boolean(readOnly)}
								undoing={statementReview.undoing}
								undoError={statementReview.undoError}
								onUndo={statementReview.undo}
							/>
						)}
						{savedTransaction.kind === "schedule" && (
							<div
								ref={scheduleSectionRef}
								id={`${edit.formId}-schedule-section`}
								className="scroll-mt-4"
							>
								<ScheduleCapsule
									savedTransaction={savedTransaction}
									draft={edit.draft}
									updateDraft={edit.updateDraft}
									locked={!canEdit}
									scheduleControlId={`${edit.formId}-schedule`}
									controlRef={scheduleControlRef}
								/>
							</div>
						)}
						<MoreOptions
							savedTransaction={savedTransaction}
							transactions={allTransactions}
							transactionsLoaded={transactionsLoaded}
							draft={edit.draft}
							updateDraft={edit.updateDraft}
							locked={!canEdit}
							categoryReadOnly={Boolean(readOnly)}
							occurrenceOptions={occurrenceOptions}
							staleClaimName={linkedScheduleName}
						/>
						{savedTransaction.kind === "schedule" &&
							(savedTransactions === null ? (
								<p role="status" className="mt-4 text-sm text-muted-foreground">
									Loading recorded transactions…
								</p>
							) : (
								<ScheduleHistory
									scheduleId={savedTransaction.id}
									allTransactions={canonicalTransactions}
									accounts={fullAccounts}
									startDate={savedTransaction.startDate}
									onSelect={setHistorySelection}
									readOnly={Boolean(readOnly)}
								/>
							))}
						{saveError && <FieldError>{saveError}</FieldError>}
						{edit.saving && (
							<p className="mt-2 text-xs text-muted-foreground" role="status">
								Saving…
							</p>
						)}
						<ReadOnlyNotice
							savedTransaction={savedTransaction}
							appReadOnly={readOnly}
						/>
					</form>
					{once && (
						<TransactionAnalysisPanel
							transactionId={savedTransaction.id}
							readOnly={Boolean(readOnly) || managedLoanSchedule}
						/>
					)}
					{once && (
						<div id={`${edit.formId}-receipts`} className="scroll-mt-4">
							<ReceiptPanel
								transaction={savedTransaction}
								readOnly={Boolean(readOnly) || managedLoanSchedule}
							/>
						</div>
					)}
				</SheetBody>
				<EditorActionBar
					onCancel={() => {
						if (edit.requestClose()) onClose();
					}}
					saveLabel="Save changes"
					saving={edit.saving}
					saveDisabled={edit.saveBlocked || !edit.dirty}
					form={edit.formId}
					className="mt-auto"
					leading={
						<div className="flex flex-wrap items-center gap-4">
							{once && (
								<Button
									type="button"
									variant="link"
									onClick={() => setSharingOpen(true)}
									aria-label={`Sharing status: ${sharingLabel}. Open sharing settings`}
									aria-haspopup="dialog"
								>
									{sharedCount > 0 ? (
										<UsersRound size={14} aria-hidden="true" />
									) : (
										<LockKeyhole size={14} aria-hidden="true" />
									)}
									<span>{sharingLabel}</span>
								</Button>
							)}
							{savedTransaction.kind === "schedule" && (
								<Button
									type="button"
									variant="link"
									onClick={scrollToSchedule}
									aria-label="Recurring schedule. Go to schedule"
								>
									<Repeat size={14} aria-hidden="true" />
									<span>Recurring schedule</span>
								</Button>
							)}
							{once && (
								<TransactionInsightsTrigger
									count={insightSuggestions.length}
									onClick={() => setInsightsOpen(true)}
								/>
							)}
						</div>
					}
				/>
			</SheetContent>
			<DiscardConfirm
				open={edit.confirmCancel}
				title="Discard unsaved changes?"
				description="Closing now loses the edits in this form. Continue editing to keep them, or discard them."
				onContinue={edit.setConfirmCancel}
				onDiscard={edit.discardAndClose}
			/>
			{once && insightsOpen && (
				<Sheet
					open
					onOpenChange={(open) => {
						if (!open) setInsightsOpen(false);
					}}
				>
					<SheetContent side="right">
						<SheetHeader>
							<SheetTitle>Suggestions</SheetTitle>
							<SheetDescription>
								Small checks to improve future estimates
							</SheetDescription>
						</SheetHeader>
						<SheetBody>
							<TransactionInsightsPanel
								suggestions={insightSuggestions}
								names={insightNames}
								readOnly={insightReadOnly}
								onDone={() => setInsightsOpen(false)}
								onMergeHold={
									savedTransaction.void || savedTransaction.pending
										? mergeHold
										: undefined
								}
								onApplyStatement={statementReview.apply}
								onChooseStatement={statementReview.choose}
								onDismissStatement={statementReview.dismiss}
							/>
						</SheetBody>
					</SheetContent>
				</Sheet>
			)}
			{once && sharingOpen && (
				<Sheet
					open
					onOpenChange={(open) => {
						if (!open) setSharingOpen(false);
					}}
				>
					<SheetContent side="right">
						<SheetHeader>
							<SheetTitle>Sharing</SheetTitle>
							<SheetDescription className="sr-only">
								Sharing settings for this transaction
							</SheetDescription>
						</SheetHeader>
						<SheetBody>
							<TransactionSharing
								transactionId={savedTransaction.id}
								readOnly={Boolean(readOnly) || managedLoanSchedule}
							/>
						</SheetBody>
					</SheetContent>
				</Sheet>
			)}
			{historySelection && (
				<TransactionDetail
					key={historySelection.id}
					transaction={scheduleTransaction({
						transaction: historySelection,
						accounts: fullAccounts,
						startDate: savedTransaction.startDate,
					})}
					savedTransaction={historySelection}
					accounts={accounts}
					readOnly={readOnly}
					onClose={() => setHistorySelection(null)}
				/>
			)}
			{datesOpen && (
				<TransactionDateModal
					occurred={edit.draft.startDate}
					posted={edit.draft.postedDate}
					pending={edit.draft.pending}
					postedLocked={!canEdit}
					onClose={() => setDatesOpen(false)}
					onApply={(occurredDate, postedDate) => {
						const wasLifecycle = edit.draft.pending || edit.draft.void;
						const settles = wasLifecycle && postedDate.trim() !== "";
						edit.updateDraft(
							{
								startDate: occurredDate,
								postedDate,
								pending: settles ? false : edit.draft.pending,
								void: settles ? false : edit.draft.void,
								enabled: settles ? true : edit.draft.enabled,
							},
							"schedule",
						);
						setDatesOpen(false);
					}}
				/>
			)}
			{confirmingRecurring && (
				<AlertDialog
					open
					onOpenChange={(open) => {
						if (!open && !recurring.marking) {
							setConfirmingRecurring(false);
							setRecurringIntervalValid(true);
							recurring.clearError();
						}
					}}
				>
					<AlertDialogContent>
						<AlertDialogHeader>
							<p className="mb-2 type-eyebrow">Changes</p>
							<AlertDialogTitle>
								{`Make ${savedTransaction.name} recurring?`}
							</AlertDialogTitle>
							<AlertDialogDescription>
								This creates a schedule starting on this transaction date. The
								transaction stays recorded and unchanged.
							</AlertDialogDescription>
						</AlertDialogHeader>
						<RecurrenceFields
							recurrence={recurringRecurrence}
							startDate={savedTransaction.startDate}
							onChange={setRecurringRecurrence}
							onIntervalValidityChange={setRecurringIntervalValid}
							disabled={recurring.marking}
							idPrefix={`${edit.formId}-recurring`}
						/>
						{!recurringIntervalValid && (
							<FieldError>Enter a repeat interval from 1 to 99.</FieldError>
						)}
						{recurring.error && <FieldError>{recurring.error}</FieldError>}
						<AlertDialogFooter>
							<AlertDialogCancel disabled={recurring.marking}>
								Keep one-time
							</AlertDialogCancel>
							<AlertDialogAction
								disabled={recurring.marking || !recurringIntervalValid}
								onClick={() => void recurring.mark(recurringRecurrence)}
							>
								{recurring.marking ? "Creating…" : "Create schedule"}
							</AlertDialogAction>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>
			)}
			{confirmingDelete && (
				<AlertDialog
					open
					onOpenChange={(open) => {
						if (!open && !deleting) {
							setConfirmingDelete(false);
							setDeleteError(null);
						}
					}}
				>
					<AlertDialogContent>
						<AlertDialogHeader>
							<p className="mb-2 type-eyebrow">Changes</p>
							<AlertDialogTitle>
								{`Delete ${savedTransaction.name}?`}
							</AlertDialogTitle>
							<AlertDialogDescription>
								{savedTransaction.kind === "schedule"
									? "This deletes the schedule immediately. Its recorded transactions stay."
									: "This deletes the transaction immediately. It is removed from the saved model."}
							</AlertDialogDescription>
						</AlertDialogHeader>
						{deleteError && <FieldError>{deleteError}</FieldError>}
						<AlertDialogFooter>
							<AlertDialogCancel disabled={deleting}>
								{savedTransaction.kind === "schedule"
									? "Keep schedule"
									: "Keep transaction"}
							</AlertDialogCancel>
							<AlertDialogAction
								variant="destructive"
								disabled={deleting}
								onClick={() => void removeTransaction()}
							>
								{deleting
									? "Deleting…"
									: savedTransaction.kind === "schedule"
										? "Delete schedule"
										: "Delete transaction"}
							</AlertDialogAction>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>
			)}
			{confirmingEndSchedule && (
				<AlertDialog
					open
					onOpenChange={(open) => {
						if (!open && !endingSchedule) {
							setConfirmingEndSchedule(false);
							setEndScheduleError(null);
						}
					}}
				>
					<AlertDialogContent>
						<AlertDialogHeader>
							<p className="mb-2 type-eyebrow">Changes</p>
							<AlertDialogTitle>
								{`End ${savedTransaction.name} with a transaction?`}
							</AlertDialogTitle>
							<AlertDialogDescription>
								This records one transaction with the schedule amount and
								accounts. The schedule ends and no further occurrences are
								planned.
							</AlertDialogDescription>
						</AlertDialogHeader>
						<Field>
							<FieldLabel htmlFor="end-schedule-date">
								Transaction date
							</FieldLabel>
							<Input
								id="end-schedule-date"
								type="date"
								name="endScheduleDate"
								required
								disabled={endingSchedule}
								value={endScheduleDate}
								onChange={(event) => setEndScheduleDate(event.target.value)}
							/>
						</Field>
						{endScheduleError && <FieldError>{endScheduleError}</FieldError>}
						<AlertDialogFooter>
							<AlertDialogCancel disabled={endingSchedule}>
								Keep schedule
							</AlertDialogCancel>
							<AlertDialogAction
								disabled={endingSchedule}
								onClick={() => void endSchedule()}
							>
								{endingSchedule ? "Recording…" : "Record transaction"}
							</AlertDialogAction>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>
			)}
		</Sheet>
	);
}
