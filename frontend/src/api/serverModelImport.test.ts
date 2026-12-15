import { afterEach, describe, expect, it, vi } from "vitest";
import { ok } from "../mocks/fetch.ts";
import type { FinancialModel } from "./contracts.ts";
import {
	importServerModel,
	ServerModelImportError,
	type ServerModelImportOptions,
} from "./serverModelImport.ts";

const emptyModel: FinancialModel = {
	sourcePath: "models/current",
	accounts: [],
	checkpoints: [],
	transactions: [],
	schedules: [],
	evaluations: {
		financialIndependence: [],
		netWorthThreshold: [],
		accountBalance: [],
		transactionFulfillment: [],
		cycleFulfillment: [],
	},
};

const model: FinancialModel = {
	...emptyModel,
	sourcePath: "models/reviewed-model",
	accounts: [
		{
			id: "checking",
			name: "Checking",
			kind: "cash",
			minBalance: null,
			maxBalance: null,
			color: null,
			enabled: true,
			statementClosingDay: 19,
			statementClosingDaySource: null,
			kindSource: null,
		},
	],
};

function setup() {
	const fetcher = vi.fn(async () => ok({}));
	vi.stubGlobal("fetch", fetcher);
	const recover = vi.fn(async () => true);
	const options: ServerModelImportOptions = { recover };
	return {
		fetcher,
		recover,
		run: () => importServerModel({ ...options, model }),
	};
}

afterEach(() => {
	vi.unstubAllGlobals();
	vi.restoreAllMocks();
});

describe("initial server model recovery", () => {
	it.each([true, false])(
		"delegates activation and returns %s without uploading anything itself",
		async (activated) => {
			const { run, recover, fetcher } = setup();
			recover.mockResolvedValue(activated);
			expect(await run()).toBe(activated);
			expect(recover).toHaveBeenCalledExactlyOnceWith(model);
			expect(fetcher).not.toHaveBeenCalled();
		},
	);

	it("rejects a preview whose account rows lack a kind before activation", async () => {
		const { fetcher, recover } = setup();
		const result = await importServerModel({
			model: {
				...model,
				accounts: [{ id: "checking", name: "Checking", enabled: true }],
			},
			recover,
		});
		expect(result).toBeInstanceOf(ServerModelImportError);
		expect(String((result as Error).message)).toContain("kind");
		expect(fetcher).not.toHaveBeenCalled();
		expect(recover).not.toHaveBeenCalled();
	});
});
