import { describe, expect, it } from "vitest";
import {
	resolveStoredIds,
	toggleEffectiveId,
} from "./safeSpendingSelection.ts";

const ids = ["card", "loan", "utilities"];

describe("resolveStoredIds", () => {
	it("reads the server-owned automatic set when nothing is stored", () => {
		expect(resolveStoredIds(null, ids, ["card", "loan"])).toEqual([
			"card",
			"loan",
		]);
	});

	it("drops unknown ids from the automatic set against current rows", () => {
		expect(resolveStoredIds(null, ["card"], ["card", "gone"])).toEqual([
			"card",
		]);
	});

	it("keeps an explicit selection, even when empty", () => {
		expect(resolveStoredIds(["loan"], ids, ["card"])).toEqual(["loan"]);
		expect(resolveStoredIds([], ids, ["card"])).toEqual([]);
	});

	it("drops unknown ids from an explicit selection without falling back", () => {
		expect(resolveStoredIds(["gone"], ids, ["card"])).toEqual([]);
	});
});

describe("toggleEffectiveId", () => {
	it("removes an id from an explicit selection", () => {
		expect(toggleEffectiveId(["card", "loan"], ids, "card", ids)).toEqual([
			"loan",
		]);
	});

	it("adds an id to an explicit selection", () => {
		expect(toggleEffectiveId(["card"], ids, "loan", ids)).toEqual([
			"card",
			"loan",
		]);
	});

	it("stores null when the toggle covers the automatic set", () => {
		expect(
			toggleEffectiveId(["card", "loan"], ids, "utilities", ids),
		).toBeNull();
		expect(
			toggleEffectiveId(["card", "utilities"], ids, "loan", ids),
		).toBeNull();
	});

	it("keeps an explicit empty list when the toggle clears the selection", () => {
		expect(toggleEffectiveId(["card"], ids, "card", ids)).toEqual([]);
	});

	it("toggles against the automatic set when nothing is stored", () => {
		expect(toggleEffectiveId(null, ids, "card", ["loan"])).toEqual([
			"loan",
			"card",
		]);
	});

	it("keeps an explicit list that extends a strict-subset automatic set", () => {
		expect(toggleEffectiveId(null, ids, "loan", ["card"])).toEqual([
			"card",
			"loan",
		]);
		expect(
			toggleEffectiveId(["card", "loan"], ids, "utilities", ["card"]),
		).toEqual(["card", "loan", "utilities"]);
	});
});
