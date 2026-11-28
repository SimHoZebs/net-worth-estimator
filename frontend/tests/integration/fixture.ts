import { request } from "@playwright/test";

// The fixtureapi harness owns the recorded baseline. Resetting before each
// test keeps server state from leaking between tests that save.
export const FIXTURE_API =
	process.env.FIXTURE_API_ORIGIN ??
	`http://127.0.0.1:${process.env.TEST_API_PORT ?? 8799}`;

export interface FixtureOptions {
	readOnly?: boolean;
	pinnedEvaluationIds?: string[];
	bulk?: string;
	bankTransactions?: {
		id: string;
		description: string;
		amount: string;
		posted: number;
		pending?: boolean;
		extra?: Record<string, string>;
	}[];
	syncLink?: {
		bridgeAccountId: string;
		modelAccountId: string;
		bridgeName: string;
		institution?: string;
		currency?: string;
	};
}

export async function resetFixture(
	options: FixtureOptions = {},
): Promise<void> {
	const api = await request.newContext();
	try {
		const response = await api.post(`${FIXTURE_API}/__fixture/reset`, {
			data: {
				readOnly: options.readOnly ?? false,
				bankTransactions: options.bankTransactions,
				bulk: options.bulk,
				syncLink: options.syncLink
					? { currency: "USD", ...options.syncLink }
					: undefined,
			},
		});
		if (!response.ok())
			throw new Error(
				`fixture reset failed: ${response.status()} ${await response.text()}`,
			);
		if (options.pinnedEvaluationIds) {
			const pins = await api.put(`${FIXTURE_API}/v1/pinned-evaluations`, {
				data: { instanceIds: options.pinnedEvaluationIds },
			});
			if (!pins.ok()) throw new Error(`fixture pins failed: ${pins.status()}`);
		}
	} finally {
		await api.dispose();
	}
}

export async function readSavedServerModel() {
	const api = await request.newContext();
	try {
		const response = await api.get(`${FIXTURE_API}/v1/financial-model`);
		if (!response.ok())
			throw new Error(`model read failed: ${response.status()}`);
		const body = await response.json();
		type transaction = {
			id: string;
			name: string;
			source?: string;
			sourceAccountId: string | null;
			destinations: string[] | null;
			readOnly?: boolean;
			amount: { config: { expression?: string } };
			claim?: { scheduleId: string; occurrenceDate: string } | null;
		};
		type account = { id: string; minBalance: number };
		return {
			accounts: body.model.accounts as account[],
			transactions: (body.model.transactions as transaction[]).map((row) => ({
				...row,
				syncOwned: Boolean(row.source && row.source !== "user"),
				readOnly: row.readOnly ?? false,
			})),
			schedules: (body.model.schedules ?? []) as transaction[],
		};
	} finally {
		await api.dispose();
	}
}

