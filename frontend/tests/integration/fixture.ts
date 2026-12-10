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
		// Stamp onboarding so the onboarding page does not cover unrelated
		// specs; onboarding itself is covered by unit tests. Tests
		// that need the unstamped state can clear it through the same API.
		// Read-only fixtures cannot PUT at all, and onboarding stays closed
		// there through its read-only gate, so they need no stamp.
		if (!options.readOnly) await stampFixtureOnboarding(api);
	} finally {
		await api.dispose();
	}
}

/**
 * Stamp `onboardedAt` on the fixture financial profile after a direct
 * `__fixture/reset` (which deletes the profile row). Specs that seed through
 * direct resets call this so first-run onboarding stays out of their way.
 */
export async function stampFixtureOnboarding(api: {
	get: (url: string) => Promise<{
		ok(): boolean;
		status(): number;
		text(): Promise<string>;
		json(): Promise<unknown>;
	}>;
	put: (
		url: string,
		options: { data: Record<string, unknown> },
	) => Promise<{ ok(): boolean; status(): number; text(): Promise<string> }>;
}): Promise<void> {
	const current = await api.get(`${FIXTURE_API}/v1/financial-profile`);
	if (!current.ok())
		throw new Error(
			`fixture profile read failed: ${current.status()} ${await current.text()}`,
		);
	const { profile } = (await current.json()) as {
		profile: Record<string, unknown>;
	};
	if (profile.onboardedAt === null) {
		const stamped = await api.put(`${FIXTURE_API}/v1/financial-profile`, {
			data: { ...profile, onboardedAt: new Date().toISOString() },
		});
		if (!stamped.ok())
			throw new Error(
				`fixture profile stamp failed: ${stamped.status()} ${await stamped.text()}`,
			);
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

export interface SharingSeedTransaction {
	name: string;
	amount: string;
	day?: string;
	pending?: boolean;
}

export interface SharingSeed {
	groupId: string;
	owner: string;
	transactions: Array<{ id: string; name: string }>;
}

/** Seed one group with granted transactions for the fixture user to view. */
export async function seedSharingFixture(
	groupName: string,
	ownerDisplay: string,
	transactions: SharingSeedTransaction[],
): Promise<SharingSeed> {
	const api = await request.newContext();
	try {
		const response = await api.post(`${FIXTURE_API}/__fixture/sharing`, {
			data: { groupName, ownerDisplay, transactions },
		});
		if (!response.ok())
			throw new Error(
				`sharing seed failed: ${response.status()} ${await response.text()}`,
			);
		return (await response.json()) as SharingSeed;
	} finally {
		await api.dispose();
	}
}

export interface InboxSeed {
	owner: string;
	transactions: Array<{ id: string; name: string }>;
	revoked: Array<{ id: string; name: string }>;
}

/** Seed direct shares to the fixture user. Named transactions in `revoked` are
 * taken back before the test starts, so they surface on the canceled tab. */
export async function seedInboxFixture(
	transactions: SharingSeedTransaction[],
	revoked: string[] = [],
): Promise<InboxSeed> {
	const api = await request.newContext();
	try {
		const response = await api.post(`${FIXTURE_API}/__fixture/inbox`, {
			data: { transactions, revoked },
		});
		if (!response.ok())
			throw new Error(
				`inbox seed failed: ${response.status()} ${await response.text()}`,
			);
		return (await response.json()) as InboxSeed;
	} finally {
		await api.dispose();
	}
}
