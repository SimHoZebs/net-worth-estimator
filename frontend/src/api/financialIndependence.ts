import type { Evaluation } from "../domain/model.ts";
import type {
	FinancialIndependenceAnalysis,
	FinancialIndependenceRange,
	IndependenceCandidate,
	IndependenceOutcome,
} from "../domain/financialIndependence.ts";
import { independenceVerdict } from "../domain/financialIndependence.ts";
import { dateLabel, money, percent } from "../domain/format.ts";
import { parseUnion } from "../domain/guards.ts";
import type { EvaluationDisplay } from "../domain/result.ts";
import type {
	FIProbabilisticResult,
	FIRow,
	FIRunOutcome,
	FinancialIndependenceEnvelope,
	FinancialIndependenceEvaluation,
	FinancialIndependenceSourceConfig,
} from "./contracts.ts";

/** Display names the analysis needs, shared by the model and row sources. */
type ProjectionNaming = {
	accounts?: { id: string; name: string }[];
	transactions?: { id: string; name: string }[];
	schedules?: { id: string; name: string }[];
};

function mapOutcome(raw: FIRunOutcome): IndependenceOutcome | null {
	const kind = parseUnion(raw.status, [
		"summary",
		"ineligible",
		"evaluated",
	] as const);
	if (!kind) return null;
	const first = raw.withdrawals?.firstShortfall ?? null;
	const trajectory = (raw.balanceTrajectory ?? []).flatMap((row) => {
		const accounts = row.accounts ?? [];
		return row.date && accounts.length
			? [
					{
						date: row.date,
						balance: accounts.reduce(
							(sum, account) => sum + account.balance,
							0,
						),
					},
				]
			: [];
	});
	const attempted =
		kind === "summary"
			? raw.simulationAttempted === true
			: kind === "evaluated" || trajectory.length > 0;
	const firstShortfallDate =
		raw.firstShortfallDate ??
		raw.withdrawals?.firstShortfallDate ??
		first?.date ??
		null;
	return {
		kind,
		attempted,
		cycleEstablished: raw.cycleEstablished ?? null,
		expensesFullyCovered: raw.expensesFullyCovered ?? null,
		principalReplenished: raw.principalReplenished ?? null,
		hadWithdrawalShortfall: raw.hadWithdrawalShortfall ?? null,
		firstShortfallDate,
		firstShortfall: first
			? {
					date: first.date,
					requested: first.requestedAmount,
					realized: first.realizedAmount,
					shortfall: first.shortfallAmount,
					constraints: first.constraints ?? [],
					accountIds: first.relatedAccountIds ?? [],
				}
			: null,
		startingBalance: raw.startingSelectedAssetBalance ?? null,
		endingBalance: raw.endingSelectedAssetBalance ?? null,
		endingRealBalance: raw.endingRealSelectedAssetBalance ?? null,
		trajectory,
	};
}

function mapCandidate(
	raw: FIRow,
	outcome: IndependenceOutcome | null,
): IndependenceCandidate {
	return {
		date: raw.date,
		netWorth: raw.netWorth,
		minimumNetWorth: raw.minimumNetWorth,
		minimumNetWorthMet: raw.minimumNetWorthMet,
		annualIncome: raw.annualDirectIncome,
		annualWithdrawals: raw.annualWithdrawalCapacity,
		annualCapacity: raw.totalAnnualCapacity,
		annualSpending: raw.annualExpenseTarget,
		coverage: raw.coverageRatio,
		covered: raw.isCovered,
		outcome,
		assets: (raw.assetContributions ?? []).map((asset) => ({
			accountId: asset.accountId,
			capacity: asset.annualWithdrawalCapacity,
			balance: asset.balance,
			rate: asset.withdrawalRate,
		})),
	};
}

/** The one parse of the configured evaluation window. */
function evaluationYearsOf(
	evaluation: FinancialIndependenceEvaluation,
): number | null {
	const years = evaluation.config.evaluationYears;
	return years !== undefined && years >= 1 && Number.isInteger(years)
		? years
		: null;
}

function mapAnalysis(
	evaluation: FinancialIndependenceEvaluation,
	envelope: FinancialIndependenceEnvelope | undefined,
	model: ProjectionNaming | null,
	startDate: string,
	endDate: string | null,
	horizonYears?: number | null,
): FinancialIndependenceAnalysis | null {
	if (!envelope) return null;
	const deterministic = envelope.deterministic;
	const outcomes = new Map<string, IndependenceOutcome | null>();
	for (const item of deterministic?.runOutcomes ?? []) {
		outcomes.set(item.candidateDate, mapOutcome(item));
	}
	const candidates = (deterministic?.rows ?? []).map((row) =>
		mapCandidate(row, outcomes.get(row.date) ?? null),
	);
	const firstSelfSustainingDate =
		deterministic?.milestones.firstSelfSustainingDate ?? null;
	const detailed = candidates.find(
		(candidate) =>
			(candidate.outcome?.trajectory.length ?? 0) > 0 ||
			candidate.outcome?.kind === "evaluated",
	);
	const transactions = new Map(
		[...(model?.transactions ?? []), ...(model?.schedules ?? [])].map(
			(item) => [item.id, item.name],
		),
	);
	const config = evaluation.config;
	const years = evaluationYearsOf(evaluation);
	const confidence = config.requiredConfidence;
	const base = {
		available: deterministic !== null,
		startDate,
		endDate,
		evaluationYears: years,
		principalPolicy: parseUnion(config.principalPolicy, [
			"allow-drawdown",
			"preserve-nominal-principal",
			"preserve-real-principal",
		] as const),
		requiredConfidence:
			confidence !== undefined && confidence >= 0.01 && confidence <= 1
				? confidence
				: null,
		expenseBasis: config.annualExpenseTargetBasis ?? null,
		candidates,
		firstCoverageDate: deterministic?.milestones.firstCoverageDate ?? null,
		firstSelfSustainingDate,
		defaultDate:
			detailed?.date ??
			firstSelfSustainingDate ??
			candidates.at(-1)?.date ??
			null,
		diagnostics: envelope.diagnostics,
		accountNames: Object.fromEntries(
			(model?.accounts ?? []).map((account) => [account.id, account.name]),
		),
		incomeNames: (config.sources ?? [])
			.filter(
				(
					source,
				): source is Extract<
					FinancialIndependenceSourceConfig,
					{ type: "cashflow" }
				> => source.included === true && source.type === "cashflow",
			)
			.map(
				(source) =>
					transactions.get(source.transactionId ?? "") ??
					source.transactionId ??
					"",
			),
		continuingNames: (config.continuingTransactionIds ?? []).map(
			(id) => transactions.get(id) ?? id,
		),
	};
	return { ...base, verdict: independenceVerdict(base, horizonYears) };
}

/** Map one financial independence envelope to its display row. */
export function financialIndependenceDisplay(
	evaluation: FinancialIndependenceEvaluation & {
		kind: "financialIndependence";
	},
	envelope: FinancialIndependenceEnvelope | undefined,
	model: ProjectionNaming | null,
	startDate: string,
	endDate: string | null,
	horizonYears?: number | null,
): EvaluationDisplay {
	const analysis = mapAnalysis(
		evaluation,
		envelope,
		model,
		startDate,
		endDate,
		horizonYears,
	);
	const config = evaluation.config;
	const expenseTarget = config.annualExpenseTarget ?? null;
	const sustaining = analysis?.firstSelfSustainingDate ?? null;
	const coverage = analysis?.firstCoverageDate ?? null;
	const first = analysis?.candidates[0] ?? null;
	const firstExpenseTarget = first?.annualSpending ?? expenseTarget;
	const coveredOutcome =
		analysis?.candidates.find((candidate) => candidate.date === coverage)
			?.outcome ?? null;
	const shortfallDate = coveredOutcome?.firstShortfallDate ?? null;
	const hasProgress =
		!sustaining &&
		!coverage &&
		first !== null &&
		firstExpenseTarget !== null &&
		firstExpenseTarget > 0;
	const fraction = first ? Math.max(0, first.coverage ?? 0) : 0;
	const evaluationYears = analysis?.evaluationYears ?? null;
	return {
		evaluation: evaluation as Evaluation,
		status: envelope?.status ?? "indeterminate",
		diagnostics: envelope?.diagnostics ?? [],
		firstDate: null,
		reached: false,
		alreadyMet: false,
		current: null,
		goal:
			expenseTarget !== null && expenseTarget > 0
				? `${money(expenseTarget)}/yr spending`
				: null,
		outcomeDate: sustaining ?? coverage,
		outcomeText: sustaining
			? "Satisfied"
			: coverage
				? "Covered"
				: "Beyond this horizon",
		qualifier: sustaining
			? null
			: coverage
				? shortfallDate
					? `Shortfall from ${dateLabel(shortfallDate)}`
					: evaluationYears
						? `Not sustained over ${evaluationYears} years`
						: "Not sustained"
				: !first && evaluationYears
					? `No ${evaluationYears}-year window fits`
					: null,
		progress:
			hasProgress && first
				? {
						fraction,
						current: money(first.annualCapacity ?? 0),
						share: percent(fraction),
					}
				: null,
		transactionIds: null,
		fundingGaps: [],
		financialIndependence: analysis,
	};
}

export function financialIndependenceRange(
	envelope: FinancialIndependenceEnvelope,
	count: number,
): FinancialIndependenceRange {
	const raw: FIProbabilisticResult | null = envelope.probabilistic;
	const probability = (value: number | null | undefined) =>
		value === null || value === undefined
			? null
			: Math.max(0, Math.min(1, value));
	return {
		probability: probability(raw?.fiCycleSuccessProbability),
		date: raw?.selfSustainingDate ?? null,
		dateProbability: probability(raw?.selfSustainingProbability),
		count,
	};
}
