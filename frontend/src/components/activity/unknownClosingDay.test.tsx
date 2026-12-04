import { describe, expect, it } from "vitest";
import {
	accountUpdateBody,
	type AccountEditValues,
} from "../editors/accountFields.ts";
import type { Account } from "../../domain/model.ts";

const baseline: Account = {
	id: "c",
	name: "Card",
	kind: "credit_card",
	enabled: true,
	archived: false,
	balance: 0,
	minBalance: 0,
	maxBalance: null,
	color: null,
	observedOn: "2026-01-01",
	balanceCheck: true,
	source: "Manual entry",
	readOnly: false,
	observedAt: null,
	observedBalance: null,
	availableBalance: null,
	displayBasis: "available",
	statementClosingDay: null,
};

const values = (over: Partial<AccountEditValues>): AccountEditValues => ({
	name: "Card",
	kind: "credit_card",
	enabled: true,
	balance: 0,
	displayBasis: "available",
	minBalance: 0,
	maxBalance: null,
	noCeiling: true,
	statementClosingDay: null,
	...over,
});

describe("closing day wire shape", () => {
	it("unknown sends explicit null for a card", () => {
		const body = accountUpdateBody({
			baseline,
			raw: null,
			values: values({ statementClosingDay: null }),
		});
		expect(body.statementClosingDay).toBeNull();
	});
	it("set sends a day 1..31", () => {
		const body = accountUpdateBody({
			baseline,
			raw: null,
			values: values({ statementClosingDay: 15 }),
		});
		expect(body.statementClosingDay).toBe(15);
	});
	it("clearing back to unknown sends null", () => {
		const withDay: Account = { ...baseline, statementClosingDay: 15 };
		const body = accountUpdateBody({
			baseline: withDay,
			raw: null,
			values: values({ statementClosingDay: null }),
		});
		expect(body.statementClosingDay).toBeNull();
	});
	it("non-card kinds never send a closing day", () => {
		for (const kind of ["cash", "investment", "debt", "property"] as const) {
			const body = accountUpdateBody({
				baseline: { ...baseline, kind },
				raw: null,
				values: values({ kind, statementClosingDay: 19 }),
			});
			expect("statementClosingDay" in body).toBe(false);
		}
	});
});
