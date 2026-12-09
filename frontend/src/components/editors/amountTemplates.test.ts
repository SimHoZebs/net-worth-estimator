import { describe, expect, it } from "vitest";
import type { AmountPreset } from "../../api/contracts.ts";
import { FALLBACK_TEMPLATES } from "../../domain/amountCatalog.ts";
import { amountTemplatesFromPresets } from "./amountTemplates.ts";

const custom: AmountPreset = {
	id: "preset-1",
	name: "bonus",
	label: "Yearly bonus",
	enabled: true,
	amount: {
		resolver: "expression",
		config: { expression: "base" },
		inputs: {
			base: {
				source: "provider",
				provider: "model-value",
				arguments: { id: "salary" },
			},
		},
	},
};

describe("saved amount templates", () => {
	it("keeps saved labels and definitions alongside schedule-specific choices", () => {
		const templates = amountTemplatesFromPresets([custom]);
		expect(templates.find((template) => template.id === "bonus")).toMatchObject(
			{
				label: "Yearly bonus",
				amount: custom.amount,
			},
		);
		expect(templates.map((template) => template.id)).toEqual(
			expect.arrayContaining(["schedule-percent", "owed-balance"]),
		);
	});
	it("does not duplicate a schedule-specific preset saved on the server", () => {
		const templates = amountTemplatesFromPresets([
			custom,
			{
				...custom,
				id: "preset-2",
				name: "schedule-percent",
				label: "Saved schedule share",
			},
		]);
		expect(
			templates.filter((template) => template.id === "schedule-percent"),
		).toHaveLength(1);
		expect(
			templates.find((template) => template.id === "schedule-percent")?.label,
		).toBe("Saved schedule share");
	});
});

describe("claimed-average template", () => {
	// Ten legacy stored presets predate the claimed-average recipe; existing
	// users still get it offered without a data backfill.
	const legacyPresetIds = [
		"fixed",
		"growth",
		"account-percent",
		"schedule-percent",
		"investment-growth",
		"owed-balance",
		"debt-minimum",
		"late-fee",
		"low-balance-fee",
		"federal-tax",
	];
	const legacyPresets: AmountPreset[] = legacyPresetIds.map((name, index) => ({
		...custom,
		id: `preset-${index}`,
		name,
		label: name,
	}));

	it("offers claimed-average once when a legacy stored list lacks it", () => {
		const templates = amountTemplatesFromPresets(legacyPresets);
		expect(
			templates.filter((template) => template.id === "claimed-average"),
		).toHaveLength(1);
		expect(
			templates.find((template) => template.id === "claimed-average"),
		).toBe(
			FALLBACK_TEMPLATES.find((template) => template.id === "claimed-average"),
		);
	});

	it("does not duplicate a stored claimed-average preset", () => {
		const templates = amountTemplatesFromPresets([
			...legacyPresets,
			{
				...custom,
				id: "preset-claimed",
				name: "claimed-average",
				label: "Saved claimed average",
			},
		]);
		const matches = templates.filter(
			(template) => template.id === "claimed-average",
		);
		expect(matches).toHaveLength(1);
		expect(matches[0]?.label).toBe("Saved claimed average");
	});

	it("returns the full fallback list when server data is undefined", () => {
		const templates = amountTemplatesFromPresets(undefined);
		expect(templates).toHaveLength(FALLBACK_TEMPLATES.length);
		expect(templates).toHaveLength(11);
		expect(
			templates.filter((template) => template.id === "claimed-average"),
		).toHaveLength(1);
	});
});
