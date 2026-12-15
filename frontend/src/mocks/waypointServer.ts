import { vi } from "vitest";
import type {
	FinancialModel,
	FinancialModelResponse,
	ServerStatus,
} from "../api/index.ts";
import type { AccountBalanceRow } from "../api/generated/model/accountBalanceRow.ts";
import { isoDate, todayIso } from "../domain/format.ts";
import { getUserScope } from "../auth/resourceScope.ts";
import { ok } from "./fetch.ts";
import { transactionResponse } from "./transactionResponse.ts";

// Single home for the workspace fetch fake. Smaller variants remain in a few
// focused tests; extend this module instead of adding another local stub.

export function modelFixture(): FinancialModel {
	return {
		sourcePath: "/configs/household.json",
		accounts: [
			{
				id: "cash",
				name: "Cash",
				kind: "cash",
				minBalance: 0,
				maxBalance: null,
				color: null,
				enabled: true,
				statementClosingDay: null,
				statementClosingDaySource: null,
				kindSource: null,
			},
			{
				id: "loan",
				name: "Loan",
				kind: "debt",
				minBalance: 0,
				maxBalance: null,
				color: null,
				enabled: true,
				statementClosingDay: null,
				statementClosingDaySource: null,
				kindSource: null,
			},
		],
		checkpoints: [
			{ AccountId: "cash", Balance: 100, observedAt: 1769903999 },
			{ AccountId: "loan", Balance: -40, observedAt: 1769903999 },
		],
		evaluations: {
			financialIndependence: [],
			netWorthThreshold: [
				{
					instanceId: "target",
					name: "Reach target",
					enabled: true,
					config: { target: 500 },
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		},
		transactions: [],
		schedules: [
			{
				id: "salary",
				name: "Salary",
				sourceAccountId: null,
				destinations: ["cash"],
				amount: { resolver: "expression", config: { expression: "100" } },
				recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
				startDate: "2026-02-01",
				endDate: null,
				annualCap: null,
				priority: 1,
				enabled: true,
			},
		],
		paymentTerms: [],
	};
}

/** Explicit balance responses for the default test model. */
export const defaultAccountBalanceFixture: AccountBalanceRow[] = [
	{
		id: "cash",
		name: "Cash",
		kind: "cash",
		enabled: true,
		archived: false,
		balance: 100,
		minBalance: 0,
		maxBalance: null,
		observedOn: "2026-01-31",
		hasCheckpoint: true,
		observedBalance: 100,
		observedAt: 1769903999,
		displayBasis: "available",
		statementClosingDay: null,
		statementClosingDaySource: null,
		kindSource: null,
		readOnly: false,
		syncOwned: false,
	},
	{
		id: "loan",
		name: "Loan",
		kind: "debt",
		enabled: true,
		archived: false,
		balance: -40,
		minBalance: 0,
		maxBalance: null,
		observedOn: "2026-01-31",
		hasCheckpoint: true,
		observedBalance: -40,
		observedAt: 1769903999,
		displayBasis: "available",
		statementClosingDay: null,
		statementClosingDaySource: null,
		kindSource: null,
		readOnly: false,
		syncOwned: false,
	},
];

function normalizeBalanceCut(cut = todayIso()): string {
	const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(cut);
	const cutInstant = Math.floor(
		Date.parse(dateOnly ? `${cut}T23:59:59Z` : cut) / 1000,
	);
	if (!Number.isFinite(cutInstant))
		throw new Error("as-of cut must be a valid date or timestamp");
	const asOf = isoDate(new Date(cutInstant * 1000));
	if (dateOnly && asOf !== cut)
		throw new Error("as-of cut must be a valid date or timestamp");
	return asOf;
}

function balanceRowsForModel(
	model: FinancialModel,
	fixture: AccountBalanceRow[],
): AccountBalanceRow[] {
	const byId = new Map(fixture.map((row) => [row.id, row]));
	return model.accounts.flatMap((account) => {
		const row = byId.get(account.id);
		if (!row) return [];
		return [
			{
				...row,
				id: account.id,
				name: account.name,
				kind: account.kind,
				enabled: account.enabled,
				minBalance: account.minBalance ?? row.minBalance ?? null,
				maxBalance: account.maxBalance ?? row.maxBalance ?? null,
				color: account.color ?? row.color,
				display: account.display ?? row.display,
				displayBasis: account.displayBasis ?? row.displayBasis,
				statementClosingDay:
					account.statementClosingDay ?? row.statementClosingDay ?? null,
				statementClosingDaySource:
					account.statementClosingDaySource ?? row.statementClosingDaySource,
				kindSource: account.kindSource ?? row.kindSource,
			},
		];
	});
}

export type PutCallback = (
	model: FinancialModel,
) => Error | FinancialModelResponse;

export interface TestCall {
	method: string;
	url: string;
	body?: unknown;
}

export function stubTestServer(
	put?: PutCallback,
	model = modelFixture(),
	balanceFixture: AccountBalanceRow[] = defaultAccountBalanceFixture,
) {
	const current = structuredClone(model) as FinancialModel & {
		[key: string]: unknown;
	};
	let balanceRows = structuredClone(balanceFixture);
	const balanceCuts = new Map<string, AccountBalanceRow[]>();
	const calls: TestCall[] = [];
	const modelQueue: Array<Error | FinancialModelResponse> = [];
	const statusQueue: Array<Error | ServerStatus> = [];
	const presetsQueue: Array<Error | { presets: unknown[] }> = [];
	let statusValue: ServerStatus = {
		readOnly: false,
		hasModel: true,
		syncConfigured: true,
		syncQuotaUsed: 0,
		syncQuotaLimit: 24,
	};
	let financialProfile = {
		city: null,
		monthlySavingsGoal: 0,
		statedAnnualIncome: null,
		onboardedAt: null,
	} as Record<string, unknown>;
	let revisionValue = '"sha256-test"';
	const settleCandidates = new Map<string, unknown[]>();
	let modelHold: Promise<Response> | null = null;
	let statusHold: Promise<Response> | null = null;
	let purchasesHold: Promise<Response> | null = null;
	const writeOverrides: Array<{
		match: (method: string, path: string) => boolean;
		response: Error | Record<string, unknown>;
	}> = [];
	const writeHolds: Array<{
		match: (method: string, path: string) => boolean;
		promise: Promise<unknown>;
		resolve: (value: unknown) => void;
	}> = [];
	// Groups, invites, inbox, sharing, and the shared feed: the collaboration
	// surface the page clients exercise. State starts empty; tests seed it
	// with the setters below, mirroring setBalanceRows/setStatus.
	let groupRows: Array<Record<string, unknown>> = [];
	const groupMembers = new Map<string, Array<Record<string, unknown>>>();
	const groupInviteRows = new Map<string, Array<Record<string, unknown>>>();
	const sharingPolicies = new Map<string, Record<string, unknown>>();
	let sharingGrantRows: Array<Record<string, unknown>> = [];
	const shareOutcomes = new Map<string, unknown>();
	let inboxRows: Array<Record<string, unknown>> = [];
	const sharedFeedPages = new Map<string, Record<string, unknown>>();
	let sharedTransactionRows: Array<Record<string, unknown>> = [];
	let cardTotalShareRows: Array<Record<string, unknown>> = [];
	let sharedCardTotalRows: Array<Record<string, unknown>> = [];
	// Invite codes leave the server once, on create; lists never carry them.
	const inviteCodes = new Map<string, string>();
	const scopeOwner = () =>
		(getUserScope().resource?.id ?? "").replace(/^users\//, "user:");
	const notFound = (detail: string) =>
		new Response(JSON.stringify({ status: 404, detail }), {
			status: 404,
			headers: { "content-type": "application/problem+json" },
		});
	const generatedId = (prefix: string) =>
		`${prefix}-${(globalThis.crypto.getRandomValues(new Uint32Array(1))[0]! / 4294967296).toString(36).slice(2, 10)}`;
	const storedInvite = (code: string) => {
		const inviteId = inviteCodes.get(code);
		if (!inviteId) return null;
		for (const [groupId, invites] of groupInviteRows) {
			const invite = invites.find((row) => row.id === inviteId);
			if (invite) return { groupId, invite };
		}
		return null;
	};
	const viaPut = (
		row: unknown,
	):
		| { value: unknown; issues: unknown[]; saved: boolean; revision: string }
		| Error => {
		if (!put)
			return { value: row, issues: [], saved: true, revision: revisionValue };
		const response = put(structuredClone(current) as FinancialModel);
		if (response instanceof Error) return response;
		const errors = (response.issues ?? []).filter(
			(issue) => issue.severity === "error",
		);
		return {
			value: row,
			issues: response.issues ?? [],
			saved: errors.length === 0,
			revision: response.revision ?? revisionValue,
		};
	};
	const moveIn =
		<T extends { id?: string; instanceId?: string }>(rows: T[]) =>
		(id: string, beforeId: string | null) => {
			const key = (row: T) => row.id ?? row.instanceId ?? "";
			const kept = rows.filter((row) => key(row) !== id);
			const moved = rows.find((row) => key(row) === id);
			if (!moved) return;
			if (!beforeId) {
				kept.push(moved);
			} else {
				const at = kept.findIndex((row) => key(row) === beforeId);
				kept.splice(at < 0 ? kept.length : at, 0, moved);
			}
			rows.length = 0;
			rows.push(...kept);
		};
	const evalRows = (evaluationType: string) => {
		const tables = (
			current as unknown as {
				evaluations: Record<string, { instanceId: string }[]>;
			}
		).evaluations as unknown as Record<string, { instanceId: string }[]>;
		return tables[evaluationType] ?? [];
	};
	const fail = (error: Error): never => {
		throw error;
	};
	const upsertStubCheckpoint = (
		model: FinancialModel & { [key: string]: unknown },
		balance: number | undefined,
		observedAt: number | undefined,
		accountId: string | undefined,
	) => {
		if (typeof balance !== "number" || !observedAt || !accountId) return;
		const rows = model.checkpoints as unknown as Record<string, unknown>[];
		const at = rows.findIndex(
			(row) => row.AccountId === accountId && row.observedAt === observedAt,
		);
		const checkpoint = {
			AccountId: accountId,
			Balance: balance,
			observedAt,
		};
		if (at >= 0) rows[at] = checkpoint;
		else rows.push(checkpoint);
	};
	const updateBalanceFixture = (
		accountId: string,
		body: Record<string, unknown>,
	) => {
		const account = current.accounts.find((row) => row.id === accountId);
		if (!account) return;
		const existing = balanceRows.find((row) => row.id === accountId);
		const suppliedBalance =
			typeof body.balance === "number" ? body.balance : undefined;
		const suppliedObservedAt =
			typeof body.observedAt === "number" ? body.observedAt : undefined;
		const appliesToCurrent =
			suppliedBalance !== undefined &&
			suppliedObservedAt !== undefined &&
			suppliedObservedAt <= Date.now() / 1000 &&
			(existing?.observedAt === undefined ||
				suppliedObservedAt >= existing.observedAt);
		const observedAt = appliesToCurrent
			? suppliedObservedAt
			: existing?.observedAt;
		const next: AccountBalanceRow = {
			id: account.id,
			name: account.name,
			kind: account.kind,
			enabled: account.enabled,
			archived:
				typeof body.archived === "boolean"
					? body.archived
					: (existing?.archived ?? false),
			balance: appliesToCurrent ? suppliedBalance : (existing?.balance ?? 0),
			minBalance: account.minBalance ?? null,
			maxBalance: account.maxBalance ?? null,
			color: account.color ?? undefined,
			display: account.display,
			displayBasis: account.displayBasis,
			observedOn: observedAt
				? isoDate(new Date(observedAt * 1000))
				: (existing?.observedOn ?? todayIso()),
			hasCheckpoint: appliesToCurrent || (existing?.hasCheckpoint ?? false),
			observedBalance: appliesToCurrent
				? suppliedBalance
				: existing?.observedBalance,
			observedAt,
			availableBalance:
				typeof body.availableBalance === "number"
					? body.availableBalance
					: existing?.availableBalance,
			statementClosingDay: account.statementClosingDay ?? null,
			statementClosingDaySource: account.statementClosingDaySource ?? null,
			kindSource: account.kindSource ?? null,
			readOnly:
				typeof body.readOnly === "boolean"
					? body.readOnly
					: (existing?.readOnly ?? false),
			syncOwned:
				typeof body.syncOwned === "boolean"
					? body.syncOwned
					: (existing?.syncOwned ?? false),
		};
		balanceRows = [...balanceRows.filter((row) => row.id !== accountId), next];
	};
	const fetcher = vi.fn(async (url: unknown, init?: RequestInit) => {
		const method = init?.method ?? "GET";
		const path = String(url);
		const body =
			init?.body === undefined ? undefined : JSON.parse(String(init.body));
		calls.push({ method, url: path, body });
		if (path === "/v1/financial-model" && method === "GET") {
			if (modelHold) {
				const held = modelHold;
				modelHold = null;
				return held;
			}
			const next = modelQueue.shift();
			if (next) {
				if (next instanceof Error) fail(next);
				return ok(next);
			}
			return ok({
				model: structuredClone(current),
				issues: [],
				revision: revisionValue,
			});
		}
		if (path.startsWith("/v1/cities")) {
			const query = new URLSearchParams(path.split("?")[1] ?? "");
			const prefix = (query.get("q") ?? "").toLowerCase();
			const limit = Number(query.get("limit") ?? 8) || 8;
			const fixtureCities = [
				{
					geonameId: 2988507,
					name: "Paris",
					region: "Île-de-France",
					countryCode: "FR",
					country: "France",
				},
				{
					geonameId: 4717560,
					name: "Paris",
					region: "Texas",
					countryCode: "US",
					country: "United States",
				},
			];
			return ok({
				cities:
					prefix.length < 2
						? []
						: fixtureCities
								.filter((city) => city.name.toLowerCase().startsWith(prefix))
								.slice(0, limit),
			});
		}
		if (path === "/v1/financial-profile" && method === "GET") {
			return ok({
				profile: structuredClone(financialProfile),
				likelyIncome: null,
				likelyIncomeUnavailable: "no-evidence",
			});
		}
		if (path === "/v1/financial-profile" && method === "PUT") {
			financialProfile = {
				city: null,
				monthlySavingsGoal: 0,
				statedAnnualIncome: null,
				onboardedAt: null,
				...(body as Record<string, unknown>),
			};
			return ok({
				profile: structuredClone(financialProfile),
				likelyIncome: null,
				likelyIncomeUnavailable: "no-evidence",
			});
		}
		if (path === "/v1/status") {
			if (statusHold) {
				const held = statusHold;
				statusHold = null;
				return held;
			}
			const next = statusQueue.shift();
			if (next) {
				if (next instanceof Error) fail(next);
				return ok(next);
			}
			return ok(statusValue);
		}
		if (path === "/v1/amount-presets" && method === "GET") {
			const next = presetsQueue.shift();
			if (next) {
				if (next instanceof Error) fail(next);
				return ok(next);
			}
			return ok({ presets: [] });
		}
		const [route, queryString] = String(path).split("?");
		const query = new URLSearchParams(queryString ?? "");
		const narrowRevision = revisionValue;
		const settleRoute = route?.match(
			/^\/v1\/transactions\/([^/]+)\/settle-candidates$/,
		);
		if (settleRoute && method === "GET") {
			const transactionId = settleRoute[1]!;
			return ok({
				transactionId,
				candidates: settleCandidates.get(transactionId) ?? [],
			});
		}
		// Empty-default reads for detail surfaces with no seeded evidence:
		// findings, transfer links, receipts, and schedule occurrences.
		if (route === "/v1/analysis-findings" && method === "GET") {
			return ok({ findings: [], nextCursor: "" });
		}
		if (route === "/v1/transfer-links" && method === "GET") {
			return ok({ links: [] });
		}
		if (route === "/v1/account-classification-notices" && method === "GET") {
			return ok({ batches: [] });
		}
		const classificationBatchRoute = route?.match(
			/^\/v1\/account-classification-notices\/batch\/([^/]+)\/dismiss$/,
		);
		if (classificationBatchRoute && method === "POST") {
			return ok({ syncBatchId: classificationBatchRoute[1], dismissed: [] });
		}
		const classificationRoute = route?.match(
			/^\/v1\/account-classification-notices\/([^/]+)\/(dismiss|revert)$/,
		);
		if (classificationRoute && method === "POST") {
			const reverted = classificationRoute[2] === "revert";
			return ok({
				classification: {
					id: classificationRoute[1],
					accountId: "test-account",
					bridgeAccountId: "test-bridge",
					decidedAt: 1769903999,
					actor: "system",
					ruleVersion: "account-kind-v1",
					fromKind: null,
					toKind: "credit_card",
					signals: ["account-kind.explicit-card-phrase"],
					outcome: reverted ? "reverted" : "active",
					outcomeKind: reverted ? "cash" : null,
					outcomeAt: reverted ? 1769903999 : null,
					outcomeActor: reverted ? "owner" : "",
					dismissedAt: reverted ? null : 1769903999,
					syncBatchId: "test-batch",
				},
			});
		}
		const receiptsRoute = route?.match(
			/^\/v1\/transactions\/([^/]+)\/receipts$/,
		);
		if (receiptsRoute && method === "GET") {
			return ok({ receipts: [], extractionAvailable: false });
		}
		const occurrencesRoute = route?.match(
			/^\/v1\/schedules\/([^/]+)\/occurrences$/,
		);
		if (occurrencesRoute && method === "GET") {
			return ok({
				scheduleId: occurrencesRoute[1],
				occurrences: [],
			});
		}
		if (route === "/v1/accounts/balances" && method === "GET") {
			try {
				const requestedCut = query.get("asOf") || undefined;
				const asOf = normalizeBalanceCut(requestedCut);
				const fixture = requestedCut
					? (balanceCuts.get(requestedCut) ??
						balanceCuts.get(asOf) ??
						balanceRows)
					: balanceRows;
				return ok({
					accounts: balanceRowsForModel(current, fixture),
					asOf,
					revision: narrowRevision,
				});
			} catch (error) {
				return new Response(
					JSON.stringify({
						detail:
							error instanceof Error
								? error.message
								: "as-of cut must be a valid date or timestamp",
					}),
					{ status: 422, headers: { "content-type": "application/json" } },
				);
			}
		}
		if (route === "/v1/transactions" && method === "GET") {
			const accountId = query.get("accountId") ?? "";
			const touches = (source: unknown, destinations: unknown) => {
				if (!accountId) return true;
				if (source === accountId) return true;
				return Array.isArray(destinations) && destinations.includes(accountId);
			};
			const transactions: unknown[] = [];
			for (const transaction of current.transactions) {
				if (!touches(transaction.sourceAccountId, transaction.destinations))
					continue;
				transactions.push(transactionResponse(transaction));
			}
			return ok({ transactions, revision: narrowRevision });
		}
		if (route === "/v1/schedules" && method === "GET") {
			const accountId = query.get("accountId") ?? "";
			const touches = (source: unknown, destinations: unknown) => {
				if (!accountId) return true;
				if (source === accountId) return true;
				return Array.isArray(destinations) && destinations.includes(accountId);
			};
			const schedules = (
				current.schedules as unknown as Record<string, unknown>[]
			)
				.filter((rule) => touches(rule.sourceAccountId, rule.destinations))
				.map((rule) => ({
					annualCap: null,
					annualIncreasePercent: 0,
					destinations: null,
					endDate: null,
					sourceAccountId: null,
					...rule,
				}));
			return ok({ schedules, revision: narrowRevision });
		}
		if (route === "/v1/transactions/catalog" && method === "GET") {
			const items = [
				...(current.schedules as unknown as Record<string, unknown>[]).map(
					(rule) => ({ id: rule.id, kind: "schedule", name: rule.name }),
				),
				...(current.transactions as unknown as Record<string, unknown>[]).map(
					(transaction) => ({
						id: transaction.id,
						kind: "transaction",
						name: transaction.name,
					}),
				),
			];
			return ok({ items, revision: narrowRevision });
		}
		if (route === "/v1/evaluations/summary" && method === "GET") {
			return ok({
				evaluations: structuredClone(current.evaluations),
				revision: narrowRevision,
			});
		}
		if (route === "/v1/checkpoints" && method === "GET") {
			const accountId = query.get("accountId") ?? "";
			const since = query.get("since") ?? "";
			const until = query.get("until") ?? "";
			const checkpoints = (
				current.checkpoints as unknown as Record<string, unknown>[]
			).filter((row) => {
				if (accountId && row.AccountId !== accountId) return false;
				const day = new Date((row.observedAt as number) * 1000)
					.toISOString()
					.slice(0, 10);
				if (since && day < since) return false;
				if (until && day > until) return false;
				return true;
			});
			return ok({ checkpoints, revision: narrowRevision });
		}
		if (path === "/v1/amount-presets" && method === "POST")
			return ok({
				value: {
					...(body as Record<string, unknown>),
					id: (body as { id?: string }).id || "preset-1",
				},
				issues: [],
				saved: true,
			});
		if (path === "/v1/amount-presets/reorder" && method === "POST")
			return ok({ movedId: (body as { id: string }).id });
		const presetMatch = path.match(/^\/v1\/amount-presets\/([^/]+)$/);
		if (presetMatch) {
			if (method === "DELETE")
				return ok({ deletedId: decodeURIComponent(presetMatch[1]!) });
			return ok({ value: body, issues: [], saved: true });
		}
		const override = writeOverrides.find((entry) => entry.match(method, path));
		if (override) {
			writeOverrides.splice(writeOverrides.indexOf(override), 1);
			if (override.response instanceof Error) fail(override.response);
			return ok(override.response);
		}
		const hold = writeHolds.find((entry) => entry.match(method, path));
		if (hold) {
			writeHolds.splice(writeHolds.indexOf(hold), 1);
			await hold.promise;
		}
		const write = (apply: () => void, row: unknown) => {
			const snapshot = structuredClone(current);
			apply();
			const outcome = viaPut(row);
			if (outcome instanceof Error) {
				Object.assign(current, snapshot);
				fail(outcome);
			}
			return ok({ ...outcome });
		};
		if (path === "/v1/accounts" && method === "POST") {
			const row = {
				...structuredClone(body),
				id:
					(body as { id?: string }).id ||
					`generated-${(globalThis.crypto.getRandomValues(new Uint32Array(1))[0]! / 4294967296).toString(36).slice(2, 10)}`,
			};
			const response = write(() => {
				(current.accounts as unknown[]).push(structuredClone(row));
				upsertStubCheckpoint(
					current,
					(body as { balance?: number; observedAt?: number }).balance,
					(body as { balance?: number; observedAt?: number }).observedAt,
					(row as { id: string }).id,
				);
			}, row);
			updateBalanceFixture(
				(row as { id: string }).id,
				body as Record<string, unknown>,
			);
			return response;
		}
		let match = path.match(/^\/v1\/accounts\/([^/]+)$/);
		if (match && method === "DELETE") {
			const id = decodeURIComponent(match[1]!);
			const accounts = current.accounts;
			const target = accounts.find((row) => row.id === id);
			if (!target) throw new Error("Account not found.");
			const owner = accounts.find((row) =>
				row.display?.components?.some(
					(component) => component.accountId === id,
				),
			);
			const ids = new Set<string>([id]);
			for (const component of owner?.display?.components ?? [])
				ids.add(component.accountId);
			const touches = (source: string | null, destinations: string[] | null) =>
				(source !== null && ids.has(source)) ||
				(destinations ?? []).some((destination) => ids.has(destination));
			const bankCheckpoint = current.checkpoints.some(
				(row) =>
					ids.has(row.AccountId) &&
					typeof row.source === "string" &&
					row.source !== "" &&
					row.source !== "user",
			);
			const bankTransaction = current.transactions.some(
				(row) =>
					touches(row.sourceAccountId, row.destinations) &&
					typeof row.source === "string" &&
					row.source !== "" &&
					row.source !== "user",
			);
			if (bankCheckpoint || bankTransaction)
				throw new Error("Bank-synced accounts cannot be deleted.");
			const managedRules = new Set(
				[
					target.display?.interestScheduleId,
					target.display?.paymentScheduleId,
				].filter((value): value is string => Boolean(value)),
			);
			revisionValue = '"sha256-test-deleted"';
			const response = write(
				() => {
					current.accounts = accounts.filter((row) => !ids.has(row.id));
					current.checkpoints = current.checkpoints.filter(
						(row) => !ids.has(row.AccountId),
					);
					current.transactions = current.transactions.filter(
						(row) =>
							!touches(row.sourceAccountId, row.destinations) &&
							!ids.has(row.id),
					);
					current.schedules = current.schedules.filter(
						(row) =>
							!touches(row.sourceAccountId, row.destinations) &&
							!managedRules.has(row.id),
					);
					current.paymentTerms = (current.paymentTerms ?? []).filter(
						(row) => !ids.has(row.accountId),
					);
					current.plannedPurchases = (current.plannedPurchases ?? []).filter(
						(row) =>
							row.fundingAccountId === null || !ids.has(row.fundingAccountId),
					);
				},
				{ deletedIds: [...ids] },
			);
			balanceRows = balanceRows.filter((row) => !ids.has(row.id));
			return response;
		}
		if (match && method === "PATCH") {
			const [, id] = match;
			const response = write(() => {
				current.accounts = (current.accounts as unknown[]).map((item) =>
					(item as { id: string }).id === id
						? { ...structuredClone(body), id }
						: item,
				) as typeof current.accounts;
				upsertStubCheckpoint(
					current,
					(body as { balance?: number; observedAt?: number }).balance,
					(body as { balance?: number; observedAt?: number }).observedAt,
					id,
				);
			}, body);
			updateBalanceFixture(id!, body as Record<string, unknown>);
			return response;
		}
		if (path === "/v1/transactions" && method === "POST")
			return write(() => {
				const row = structuredClone(body) as Record<string, unknown>;
				const time =
					typeof row.time === "string" && row.time ? row.time : "00:00:00";
				const clock = time.length === 5 ? `${time}:00` : time;
				const stamp = Math.floor(
					new Date(`${String(row.date)}T${clock}Z`).getTime() / 1000,
				);
				row.transactionTime = stamp;
				row.postedTime = Math.floor(
					new Date(
						`${String(row.postedDate ?? row.date)}T00:00:00Z`,
					).getTime() / 1000,
				);
				(current.transactions as unknown[]).push(row);
			}, body);
		if (path === "/v1/model/import" && method === "POST") {
			const document = structuredClone(
				(body as { model: FinancialModel }).model,
			);
			const response = write(() => {
				for (const key of Object.keys(current)) delete current[key];
				Object.assign(current, document);
				statusValue = { ...statusValue, hasModel: true };
			}, document);
			const accountIds = new Set(current.accounts.map((account) => account.id));
			balanceRows = balanceRows.filter((row) => accountIds.has(row.id));
			balanceCuts.clear();
			return response;
		}
		const categoryMatch = path.match(
			/^\/v1\/transactions\/([^/]+)\/categorize$/,
		);
		if (categoryMatch && method === "POST") {
			const [, id] = categoryMatch;
			const category = (body as { category?: string | null }).category ?? null;
			current.transactions = (current.transactions as unknown[]).map((item) => {
				const row = item as Record<string, unknown>;
				if (row.id !== id) return item;
				const { category: _category, categorySource: _source, ...rest } = row;
				return category ? { ...rest, category, categorySource: "user" } : rest;
			}) as typeof current.transactions;
			return ok({
				transactionId: id,
				...(category ? { category, categorySource: "user" } : {}),
			});
		}
		match = path.match(/^\/v1\/transactions\/([^/]+)$/);
		if (match && method === "DELETE") {
			const [, id] = match;
			return write(() => {
				current.transactions = (current.transactions as unknown[]).filter(
					(item) => (item as { id: string }).id !== id,
				) as typeof current.transactions;
			}, undefined);
		}
		const claimMatch = path.match(
			/^\/v1\/transactions\/([^/]+)\/(claim|release)$/,
		);
		if (claimMatch && method === "POST") {
			const [, id, action] = claimMatch;
			return write(() => {
				current.transactions = (current.transactions as unknown[]).map(
					(item) => {
						const row = item as Record<string, unknown>;
						if (row.id !== id) return item;
						if (action === "release") {
							const { claim: _claim, ...rest } = row;
							return rest;
						}
						return {
							...row,
							claim: {
								scheduleId: (body as { scheduleId: string }).scheduleId,
								occurrenceDate: (body as { occurrenceDate: string })
									.occurrenceDate,
							},
						};
					},
				) as typeof current.transactions;
			}, body);
		}
		const mergeMatch = path.match(/^\/v1\/transactions\/([^/]+)\/merge$/);
		if (mergeMatch && method === "POST") {
			const [, holdId] = mergeMatch;
			const postedId =
				(body as { postedTransactionId?: string }).postedTransactionId ?? "";
			const rows = current.transactions as unknown as Array<
				Record<string, unknown>
			>;
			const hold = rows.find((row) => row.id === holdId);
			const posted = rows.find((row) => row.id === postedId);
			if (!hold || !posted) throw new Error("Transaction not found.");
			const holdClaim = hold.claim as
				| { scheduleId: string; occurrenceDate: string }
				| undefined;
			const postedClaim = posted.claim as
				| { scheduleId: string; occurrenceDate: string }
				| undefined;
			if (
				holdClaim &&
				postedClaim &&
				(holdClaim.scheduleId !== postedClaim.scheduleId ||
					holdClaim.occurrenceDate !== postedClaim.occurrenceDate)
			) {
				return ok({
					value: structuredClone(posted),
					issues: [
						{
							severity: "error",
							code: "transaction.merge.claim.conflict",
							message:
								"This hold and the posted charge record different occurrences. Release one claim before merging.",
						},
					],
					saved: false,
					revision: revisionValue,
				});
			}
			if (holdClaim && !postedClaim) posted.claim = structuredClone(holdClaim);
			current.transactions = rows.filter(
				(row) => row.id !== holdId,
			) as unknown as typeof current.transactions;
			return ok({
				value: structuredClone(posted),
				issues: [],
				saved: true,
				revision: revisionValue,
			});
		}
		const amendTransactionMatch = path.match(
			/^\/v1\/transactions\/([^/]+)\/amend$/,
		);
		if (amendTransactionMatch && method === "POST") {
			const [, id] = amendTransactionMatch;
			return write(() => {
				current.transactions = (current.transactions as unknown[]).map(
					(item) => {
						const row = item as Record<string, unknown>;
						if (row.id !== id) return item;
						return {
							...row,
							...(structuredClone(body) as Record<string, unknown>),
						};
					},
				) as typeof current.transactions;
			}, body);
		}
		const startMatch = path.match(/^\/v1\/transactions\/([^/]+)\/schedule$/);
		if (startMatch && method === "POST") {
			const [, id] = startMatch;
			const source = (current.transactions as unknown[]).find(
				(item) => (item as { id: string }).id === id,
			) as Record<string, unknown> | undefined;
			const payload = structuredClone(body) as Record<string, unknown>;
			return write(() => {
				const schedule = {
					id: (payload.id as string) || `schedule-${id}`,
					name: payload.name ?? source?.name,
					sourceAccountId:
						payload.sourceAccountId ?? source?.sourceAccountId ?? null,
					destinations: payload.destinations ?? source?.destinations ?? null,
					amount: payload.amount ?? source?.amount,
					recurrence: payload.recurrence,
					startDate: payload.startDate,
					endDate: payload.endDate ?? null,
					annualCap: null,
					priority: (current.schedules as unknown[]).length,
					enabled: payload.enabled ?? source?.enabled ?? true,
				};
				(current.schedules as unknown[]).push(schedule);
				current.transactions = (current.transactions as unknown[]).map(
					(item) => {
						const row = item as Record<string, unknown>;
						if (row.id !== id) return item;
						return {
							...row,
							claim: {
								scheduleId: schedule.id,
								occurrenceDate: schedule.startDate,
							},
						};
					},
				) as typeof current.transactions;
			}, body);
		}
		if (path === "/v1/planned-purchases" && method === "GET") {
			if (purchasesHold) {
				const held = purchasesHold;
				purchasesHold = null;
				return held;
			}
			return ok({
				plannedPurchases: (current.plannedPurchases ?? []).map((row) => ({
					...structuredClone(row),
					setAsidePerPaycheck: row.setAsidePerPaycheck ?? null,
				})),
				revision: revisionValue,
			});
		}
		if (path === "/v1/planned-purchases" && method === "POST")
			return write(() => {
				const rows = (current.plannedPurchases ??= []);
				const row = structuredClone(body) as NonNullable<
					typeof current.plannedPurchases
				>[number];
				if (row.priority === undefined)
					row.priority =
						rows.reduce((max, p) => Math.max(max, p.priority), -1) + 1;
				rows.push(row);
			}, body);
		if (path === "/v1/planned-purchases/reorder" && method === "POST")
			return write(() => {
				const rows = (current.plannedPurchases ??= []);
				moveIn(rows)(
					(body as { id: string }).id,
					(body as { beforeId?: string }).beforeId ?? null,
				);
				rows.forEach((row, priority) => {
					row.priority = priority;
				});
			}, undefined);
		match = path.match(/^\/v1\/planned-purchases\/([^/]+)$/);
		if (match) {
			const [, id] = match;
			return write(
				() => {
					const rows = current.plannedPurchases ?? [];
					current.plannedPurchases =
						method === "PATCH"
							? rows.map((row) =>
									row.id === id
										? { ...(structuredClone(body) as typeof row), id }
										: row,
								)
							: rows.filter((row) => row.id !== id);
				},
				method === "PATCH" ? body : undefined,
			);
		}
		if (path === "/v1/schedules" && method === "POST")
			return write(() => {
				const rules = current.schedules as unknown as Record<string, unknown>[];
				const next = structuredClone(body) as Record<string, unknown>;
				if (typeof next.priority !== "number") {
					let max = -1;
					for (const rule of rules) {
						if (typeof rule.priority === "number" && rule.priority > max)
							max = rule.priority as number;
					}
					next.priority = max + 1;
				}
				rules.push(next);
			}, body);
		match = path.match(/^\/v1\/schedules\/([^/]+)$/);
		if (match && method === "DELETE") {
			const [, id] = match;
			return write(() => {
				current.schedules = (current.schedules as unknown[]).filter(
					(item) => (item as { id: string }).id !== id,
				) as typeof current.schedules;
			}, undefined);
		}
		const amendScheduleMatch = path.match(/^\/v1\/schedules\/([^/]+)\/amend$/);
		if (amendScheduleMatch && method === "POST") {
			const [, id] = amendScheduleMatch;
			return write(() => {
				current.schedules = (current.schedules as unknown[]).map((item) =>
					(item as { id: string }).id === id
						? { ...(item as object), ...(structuredClone(body) as object), id }
						: item,
				) as typeof current.schedules;
			}, body);
		}
		const rescheduleMatch = path.match(
			/^\/v1\/schedules\/([^/]+)\/reschedule$/,
		);
		if (rescheduleMatch && method === "POST") {
			const [, id] = rescheduleMatch;
			return write(() => {
				current.schedules = (current.schedules as unknown[]).map((item) =>
					(item as { id: string }).id === id
						? { ...(item as object), ...(structuredClone(body) as object), id }
						: item,
				) as typeof current.schedules;
			}, body);
		}
		const moveScheduleMatch = path.match(/^\/v1\/schedules\/([^/]+)\/move$/);
		if (moveScheduleMatch && method === "POST") {
			const [, id] = moveScheduleMatch;
			return write(() => {
				moveIn(current.schedules as { id?: string; instanceId?: string }[])(
					id!,
					(body as { beforeId: string | null }).beforeId ?? null,
				);
			}, undefined);
		}
		const endMatch = path.match(
			/^\/v1\/schedules\/([^/]+)\/end-with-transaction$/,
		);
		if (endMatch && method === "POST") {
			const [, id] = endMatch;
			const schedule = (current.schedules as unknown[]).find(
				(item) => (item as { id: string }).id === id,
			) as Record<string, unknown> | undefined;
			const payload = structuredClone(body) as Record<string, unknown>;
			return write(() => {
				current.schedules = (current.schedules as unknown[]).filter(
					(item) => (item as { id: string }).id !== id,
				) as typeof current.schedules;
				const time =
					typeof payload.time === "string" && payload.time
						? payload.time
						: "00:00:00";
				const clock = time.length === 5 ? `${time}:00` : time;
				const stamp = Math.floor(
					new Date(`${String(payload.date)}T${clock}Z`).getTime() / 1000,
				);
				const transaction = {
					id: (payload.id as string) || `transaction-${id}`,
					name: schedule?.name,
					sourceAccountId:
						payload.sourceAccountId ?? schedule?.sourceAccountId ?? null,
					destinations: payload.destinations ?? schedule?.destinations ?? null,
					amount: payload.amount ?? schedule?.amount,
					postedTime: Math.floor(
						new Date(
							`${String(payload.postedDate ?? payload.date)}T00:00:00Z`,
						).getTime() / 1000,
					),
					transactionTime: stamp,
					enabled: payload.enabled ?? schedule?.enabled ?? true,
				};
				(current.transactions as unknown[]).push(transaction);
			}, undefined);
		}
		const { type: evaluationType, ...evaluationRow } = (body ?? {}) as {
			type?: string;
			[key: string]: unknown;
		};
		if (path === "/v1/evaluations" && method === "POST")
			return write(() => {
				if (typeof evaluationType === "string")
					evalRows(evaluationType).push(
						structuredClone(evaluationRow) as { instanceId: string },
					);
			}, evaluationRow);
		match = path.match(/^\/v1\/evaluations\/([^/]+)$/);
		if (match && method === "PATCH") {
			const [, instanceId] = match;
			return write(() => {
				if (typeof evaluationType === "string") {
					const tables = (
						current as unknown as {
							evaluations: Record<string, { instanceId: string }[]>;
						}
					).evaluations as unknown as Record<string, { instanceId: string }[]>;
					for (const table of Object.values(tables)) {
						const at = table.findIndex(
							(item) => item.instanceId === instanceId,
						);
						if (at >= 0) table.splice(at, 1);
					}
					evalRows(evaluationType).push(
						structuredClone(evaluationRow) as { instanceId: string },
					);
				}
			}, evaluationRow);
		}
		if (match) {
			const [, instanceId] = match;
			return write(() => {
				for (const table of Object.values(
					(
						current as unknown as {
							evaluations: Record<string, { instanceId: string }[]>;
						}
					).evaluations as unknown as Record<string, { instanceId: string }[]>,
				)) {
					const at = table.findIndex((item) => item.instanceId === instanceId);
					if (at >= 0) table.splice(at, 1);
				}
			}, undefined);
		}
		if (path === "/v1/payment-terms" && method === "GET") {
			return ok({
				paymentTerms: structuredClone(current.paymentTerms),
				revision: revisionValue,
			});
		}
		if (path === "/v1/payment-terms" && method === "POST") {
			const terms = structuredClone(body) as Record<string, unknown>;
			return write(() => {
				const rows = (current.paymentTerms ??= []) as unknown as Record<
					string,
					unknown
				>[];
				const at = rows.findIndex((row) => row.accountId === terms.accountId);
				if (at >= 0) rows[at] = terms;
				else rows.push(terms);
			}, terms);
		}
		match = path.match(/^\/v1\/payment-terms\/([^/]+)$/);
		if (match && method === "DELETE") {
			const [, accountId] = match;
			return write(() => {
				current.paymentTerms = (
					current.paymentTerms as unknown as Record<string, unknown>[]
				).filter(
					(row) => row.accountId !== decodeURIComponent(accountId!),
				) as unknown as typeof current.paymentTerms;
			}, undefined);
		}
		if (route === "/v1/groups" && method === "GET")
			return ok({ groups: structuredClone(groupRows) });
		if (route === "/v1/groups" && method === "POST") {
			const next = {
				id: generatedId("group"),
				name: (body as { name?: string }).name ?? "Group",
				role: "owner",
				memberCount: 1,
				createdAt: 1,
			};
			groupRows = [...groupRows, next];
			groupMembers.set(next.id, []);
			groupInviteRows.set(next.id, []);
			return ok({ group: structuredClone(next) });
		}
		match = (route ?? "").match(/^\/v1\/groups\/([^/]+)$/);
		if (match) {
			const id = decodeURIComponent(match[1]!);
			if (method === "GET") {
				const group = groupRows.find((row) => row.id === id);
				if (!group) return notFound("Group not found.");
				return ok({
					group: structuredClone(group),
					members: structuredClone(groupMembers.get(id) ?? []),
				});
			}
			if (method === "PATCH") {
				groupRows = groupRows.map((row) =>
					row.id === id ? { ...row, ...(body as object) } : row,
				);
				const group = groupRows.find((row) => row.id === id);
				if (!group) return notFound("Group not found.");
				return ok({ group: structuredClone(group) });
			}
			if (method === "DELETE") {
				if (!groupRows.some((row) => row.id === id))
					return notFound("Group not found.");
				groupRows = groupRows.filter((row) => row.id !== id);
				groupMembers.delete(id);
				groupInviteRows.delete(id);
				sharingPolicies.delete(id);
				return ok({ deleted: id });
			}
		}
		const leaveMatch = (route ?? "").match(/^\/v1\/groups\/([^/]+)\/leave$/);
		if (leaveMatch && method === "POST") {
			const id = decodeURIComponent(leaveMatch[1]!);
			if (!groupRows.some((row) => row.id === id))
				return notFound("Group not found.");
			groupRows = groupRows.filter((row) => row.id !== id);
			return ok({ left: id });
		}
		const invitesMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/invites$/,
		);
		if (invitesMatch) {
			const groupId = decodeURIComponent(invitesMatch[1]!);
			if (method === "GET")
				return ok({
					invites: structuredClone(groupInviteRows.get(groupId) ?? []),
				});
			if (method === "POST") {
				const payload = body as { maxUses?: number; ttlDays?: number };
				const id = generatedId("invite");
				const code = generatedId("code");
				const invite = {
					id,
					groupId,
					expiresAt: 2,
					maxUses: payload.maxUses ?? 5,
					usedCount: 0,
					createdAt: 1,
				};
				groupInviteRows.set(groupId, [
					...(groupInviteRows.get(groupId) ?? []),
					invite,
				]);
				inviteCodes.set(code, id);
				return ok({ invite: structuredClone(invite), code });
			}
		}
		const revokeMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/invites\/([^/]+)$/,
		);
		if (revokeMatch && method === "DELETE") {
			const groupId = decodeURIComponent(revokeMatch[1]!);
			const inviteId = decodeURIComponent(revokeMatch[2]!);
			groupInviteRows.set(
				groupId,
				(groupInviteRows.get(groupId) ?? []).filter(
					(row) => row.id !== inviteId,
				),
			);
			return ok({ revoked: inviteId });
		}
		if (route === "/v1/invites/accept" && method === "POST") {
			const found = storedInvite((body as { code?: string }).code ?? "");
			if (!found) return notFound("Invite not found.");
			const group = groupRows.find((row) => row.id === found.groupId);
			if (!group) return notFound("Group not found.");
			return ok({ group: structuredClone(group) });
		}
		const membersMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/members$/,
		);
		if (membersMatch && method === "GET") {
			const groupId = decodeURIComponent(membersMatch[1]!);
			return ok({ members: structuredClone(groupMembers.get(groupId) ?? []) });
		}
		const memberMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/members\/([^/]+)$/,
		);
		if (memberMatch) {
			const groupId = decodeURIComponent(memberMatch[1]!);
			const accountId = decodeURIComponent(memberMatch[2]!);
			const rows = groupMembers.get(groupId) ?? [];
			if (method === "PATCH") {
				const next = {
					accountId,
					role: (body as { role?: string }).role ?? "member",
					displayName: accountId,
					joinedAt: 1,
				};
				const at = rows.findIndex((row) => row.accountId === accountId);
				groupMembers.set(
					groupId,
					at >= 0
						? rows.map((row) => (row.accountId === accountId ? next : row))
						: [...rows, next],
				);
				return ok({ updated: accountId });
			}
			if (method === "DELETE") {
				groupMembers.set(
					groupId,
					rows.filter((row) => row.accountId !== accountId),
				);
				return ok({ removed: accountId });
			}
		}
		if (route === "/v1/inbox" && method === "GET") {
			const status = query.get("status") ?? "pending";
			const visible = inboxRows.filter(
				(item) => status === "all" || item.status === status,
			);
			// The pending count spans every filter so the sidebar badge stays
			// correct whatever view the inbox is showing.
			const pendingCount = inboxRows.filter(
				(item) => item.status === "pending",
			).length;
			if (query.get("countOnly") === "1") return ok({ pendingCount });
			return ok({ items: structuredClone(visible), pendingCount });
		}
		const shareMatch = (route ?? "").match(
			/^\/v1\/inbox\/shares\/(accept|decline)$/,
		);
		if (shareMatch && method === "POST") {
			const action = shareMatch[1]!;
			const payload = body as {
				owner?: string;
				transactionId?: string;
			};
			const item = inboxRows.find(
				(row) =>
					row.transactionId === payload.transactionId &&
					(row.ownerUserId === payload.owner ||
						`users/${String(row.ownerUserId).replace(/^user:/, "")}` ===
							payload.owner),
			) as Record<string, unknown> | undefined;
			if (!item) return notFound("Share not found.");
			if (action === "accept")
				Object.assign(item, {
					status: "accepted",
					copyTransactionId: `copy-${payload.transactionId}`,
				});
			if (action === "decline") Object.assign(item, { status: "declined" });
			return ok({ item: structuredClone(item) });
		}
		const policyMatch = (route ?? "").match(
			/^\/v1\/shared\/policies\/([^/]+)$/,
		);
		if (policyMatch) {
			const groupId = decodeURIComponent(policyMatch[1]!);
			if (method === "GET") {
				const policy = sharingPolicies.get(groupId);
				if (!policy) return notFound("Sharing policy not found.");
				return ok({ policy: structuredClone(policy) });
			}
			if (method === "PUT") {
				const stored = sharingPolicies.get(groupId);
				const next = {
					ownerUserId: scopeOwner(),
					groupId,
					updatedAt: 1,
					...stored,
					...(body as object),
					version: ((stored?.version as number | undefined) ?? 0) + 1,
				};
				sharingPolicies.set(groupId, next);
				return ok({ policy: structuredClone(next) });
			}
		}
		const previewMatch = (route ?? "").match(
			/^\/v1\/shared\/policies\/([^/]+)\/preview$/,
		);
		if (previewMatch && method === "POST") {
			const groupId = decodeURIComponent(previewMatch[1]!);
			const stored = sharingPolicies.get(groupId) ?? {};
			const input = body as Record<string, unknown>;
			return ok({
				preview: {
					ownerUserId:
						(stored.ownerUserId as string | undefined) ?? scopeOwner(),
					groupId,
					enabled: (stored.enabled as boolean | undefined) ?? false,
					accountIds: input.accountIds ?? stored.accountIds ?? [],
					startDate: input.startDate ?? stored.startDate ?? "",
					...(input.endDate !== undefined ? { endDate: input.endDate } : {}),
					version: (stored.version as number | undefined) ?? 1,
					eligibleTransactions: 0,
					memberCount: 0,
				},
			});
		}
		// The audit port returns the recorded outcome when a caller repeats an
		// idempotency key, so the fake keys these outcomes the same way.
		const idempotent = (key: string, produce: () => unknown) => {
			const recorded = shareOutcomes.get(key);
			if (recorded !== undefined) return ok(structuredClone(recorded));
			const outcome = produce() as Record<string, unknown>;
			shareOutcomes.set(key, structuredClone(outcome));
			return ok(structuredClone(outcome));
		};
		if (route === "/v1/shared/grants" && method === "GET")
			return ok({ grants: structuredClone(sharingGrantRows) });
		if (route === "/v1/shared/grants" && method === "POST") {
			const payload = body as Record<string, unknown>;
			return idempotent(`grants:${String(payload.requestId)}`, () => {
				const grant = {
					ownerUserId: scopeOwner(),
					transactionId: payload.transactionId,
					audienceType: payload.audienceType,
					audienceId: payload.audienceId,
					intent: "shared",
					createdAt: 1,
				};
				sharingGrantRows = [...sharingGrantRows, grant];
				return { grant };
			});
		}
		if (route === "/v1/shared/grants" && method === "DELETE") {
			const payload = body as Record<string, unknown>;
			sharingGrantRows = sharingGrantRows.filter(
				(row) =>
					!(
						row.transactionId === payload.transactionId &&
						row.audienceType === payload.audienceType &&
						row.audienceId === payload.audienceId
					),
			);
			return ok({ revoked: payload.transactionId });
		}
		if (route === "/v1/shared/exclusions" && method === "POST") {
			const payload = body as Record<string, unknown>;
			return idempotent(`exclusions:${String(payload.requestId)}`, () => {
				const grant = {
					ownerUserId: scopeOwner(),
					transactionId: payload.transactionId,
					audienceType: payload.audienceType,
					audienceId: payload.audienceId,
					intent: "excluded",
					createdAt: 1,
				};
				return { exclusion: grant };
			});
		}
		if (route === "/v1/shared/exclusions" && method === "DELETE") {
			const payload = body as Record<string, unknown>;
			return ok({ removed: payload.transactionId });
		}
		const feedMatch = (route ?? "").match(
			/^\/v1\/shared\/groups\/([^/]+)\/feed$/,
		);
		if (feedMatch && method === "GET") {
			const groupId = decodeURIComponent(feedMatch[1]!);
			return ok(
				structuredClone(
					sharedFeedPages.get(groupId) ?? {
						groupId,
						items: [],
						totals: {
							count: 0,
							totalAmount: 0,
							varyingCount: 0,
							pendingCount: 0,
						},
						page: { nextCursor: "", hasMore: false },
					},
				),
			);
		}
		const cardTotalSharesMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/card-total-shares$/,
		);
		if (cardTotalSharesMatch && method === "GET") {
			const groupId = decodeURIComponent(cardTotalSharesMatch[1]!);
			return ok({
				shares: structuredClone(
					cardTotalShareRows.filter((row) => row.groupId === groupId),
				),
			});
		}
		if (cardTotalSharesMatch && method === "POST") {
			const groupId = decodeURIComponent(cardTotalSharesMatch[1]!);
			const payload = body as Record<string, unknown>;
			const active = cardTotalShareRows.find(
				(row) =>
					row.groupId === groupId &&
					row.accountId === payload.accountId &&
					row.revokedAt == null,
			);
			if (active) return ok({ share: structuredClone(active) });
			const share = {
				id: generatedId("share"),
				ownerUserId: scopeOwner(),
				groupId,
				accountId: payload.accountId,
				createdAt: 1,
			};
			cardTotalShareRows = [...cardTotalShareRows, share];
			return ok({ share: structuredClone(share) });
		}
		const cardTotalShareMatch = (route ?? "").match(
			/^\/v1\/groups\/([^/]+)\/card-total-shares\/([^/]+)$/,
		);
		if (cardTotalShareMatch && method === "DELETE") {
			const shareId = decodeURIComponent(cardTotalShareMatch[2]!);
			cardTotalShareRows = cardTotalShareRows.map((row) =>
				row.id === shareId ? { ...row, revokedAt: 2 } : row,
			);
			return ok({ revoked: shareId });
		}
		if (route === "/v1/shared/card-totals" && method === "GET")
			return ok({ totals: structuredClone(sharedCardTotalRows) });
		if (route === "/v1/shared/copies" && method === "POST") {
			const payload = body as Record<string, unknown>;
			return idempotent(`copies:${String(payload.requestId)}`, () => ({
				transaction: {
					id: payload.transactionId,
					name: `Shared ${payload.transactionId}`,
				},
			}));
		}
		if (route === "/v1/shared/transactions" && method === "GET")
			return ok({ shared: structuredClone(sharedTransactionRows) });
		const sharedTransactionMatch = (route ?? "").match(
			/^\/v1\/shared\/transactions\/([^/]+)\/([^/]+)\/([^/]+)$/,
		);
		if (sharedTransactionMatch && method === "GET") {
			const transactionId = decodeURIComponent(sharedTransactionMatch[3]!);
			const item = sharedTransactionRows.find(
				(row) =>
					(row.transaction as Record<string, unknown> | undefined)?.id ===
					transactionId,
			);
			if (!item) return notFound("Shared transaction not found.");
			return ok(structuredClone(item));
		}
		throw new Error(`Unexpected test API call: ${method} ${path}`);
	});
	vi.stubGlobal("fetch", fetcher);
	const modelFetches = () =>
		calls.filter((call) => call.url.endsWith("/v1/financial-model"));
	const statusFetches = () =>
		calls.filter((call) => call.url.endsWith("/v1/status"));
	return {
		ok,
		calls,
		fetcher,
		model: current as FinancialModel,
		modelFetches,
		statusFetches,
		failModelOnce: (error: Error | FinancialModelResponse) => {
			modelQueue.push(error);
		},
		failStatusOnce: (error: Error | ServerStatus) => {
			statusQueue.push(error);
		},
		failPresetsOnce: (error: Error | { presets: unknown[] }) => {
			presetsQueue.push(error);
		},
		setStatus: (status: ServerStatus) => {
			statusValue = status;
		},
		setRevision: (revision: string) => {
			revisionValue = revision;
		},
		setBalanceRows: (rows: AccountBalanceRow[]) => {
			balanceRows = structuredClone(rows);
		},
		setBalanceRowsForCut: (cut: string, rows: AccountBalanceRow[]) => {
			const asOf = normalizeBalanceCut(cut);
			const fixture = structuredClone(rows);
			balanceCuts.set(cut, fixture);
			balanceCuts.set(asOf, fixture);
		},
		setGroups: (groups: Array<object>) => {
			groupRows = structuredClone(groups) as Array<Record<string, unknown>>;
		},
		setGroupMembers: (groupId: string, members: Array<object>) => {
			groupMembers.set(
				groupId,
				structuredClone(members) as Array<Record<string, unknown>>,
			);
		},
		setGroupInvites: (groupId: string, invites: Array<object>) => {
			groupInviteRows.set(
				groupId,
				structuredClone(invites) as Array<Record<string, unknown>>,
			);
		},
		setSharingPolicy: (policy: object | null) => {
			if (policy === null) sharingPolicies.clear();
			else
				sharingPolicies.set(
					(policy as Record<string, unknown>).groupId as string,
					structuredClone(policy) as Record<string, unknown>,
				);
		},
		setSharingGrants: (grants: Array<object>) => {
			sharingGrantRows = structuredClone(grants) as Array<
				Record<string, unknown>
			>;
			shareOutcomes.clear();
		},
		setInboxItems: (items: Array<object>) => {
			inboxRows = structuredClone(items) as Array<Record<string, unknown>>;
		},
		setSharedFeed: (groupId: string, page: object) => {
			sharedFeedPages.set(
				groupId,
				structuredClone(page) as Record<string, unknown>,
			);
		},
		setSharedTransactions: (rows: Array<object>) => {
			sharedTransactionRows = structuredClone(rows) as Array<
				Record<string, unknown>
			>;
		},
		setCardTotalShares: (rows: Array<object>) => {
			cardTotalShareRows = structuredClone(rows) as Array<
				Record<string, unknown>
			>;
		},
		setSharedCardTotals: (rows: Array<object>) => {
			sharedCardTotalRows = structuredClone(rows) as Array<
				Record<string, unknown>
			>;
		},
		setSettleCandidates: (transactionId: string, candidates: unknown[]) => {
			settleCandidates.set(transactionId, candidates);
		},
		setModel: (model: FinancialModel | null) => {
			(current as { model?: unknown }).model = model;
			statusValue = { ...statusValue, hasModel: model !== null };
			if (model === null) {
				// Serve a null model until replaced; keep tables for writes.
				(modelQueue as Array<Error | FinancialModelResponse>).unshift({
					model: null,
					issues: [],
					revision: revisionValue,
				} as unknown as FinancialModelResponse);
			}
		},
		holdModel: (pending: Promise<Response>) => {
			modelHold = pending;
		},
		holdStatus: (pending: Promise<Response>) => {
			statusHold = pending;
		},
		holdPurchases: (pending: Promise<Response>) => {
			purchasesHold = pending;
		},
		holdNextWrite: (
			match: (method: string, path: string) => boolean,
			promise: Promise<unknown>,
		) => {
			let resolve!: (value: unknown) => void;
			const gate = new Promise<unknown>((inner) => {
				resolve = inner;
			});
			const entry = { match, promise: gate, resolve };
			writeHolds.push(entry);
			void promise.then(
				(value) => resolve(value),
				(value) => resolve(value),
			);
			return entry;
		},
		writeOnce: (
			match: (method: string, path: string) => boolean,
			response: Error | Record<string, unknown>,
		) => {
			writeOverrides.push({ match, response });
		},
		holdWriteOnce: (match: (method: string, path: string) => boolean) => {
			let resolve!: (value: unknown) => void;
			const gate = new Promise<unknown>((inner) => {
				resolve = inner;
			});
			const entry = { match, promise: gate, resolve };
			writeHolds.push(entry);
			return resolve;
		},
	};
}
