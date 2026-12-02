import { describe, expect, it } from "vitest";
import {
	designSystemWarnings,
	layerScaleWarnings,
} from "./lint-design-system.ts";

function files(entries: Record<string, string>): Map<string, string> {
	return new Map(Object.entries(entries));
}

const cleanTokens = [
	":root {",
	"--z-local: 10;",
	"--z-guest: 20;",
	"--z-sheet: 30;",
	"--z-dialog: 40;",
	"--z-skip: 45;",
	"--z-menu: 50;",
	"--z-toast: 60;",
	"}",
].join("\n");

function cleanFiles(): Map<string, string> {
	return files({
		"src/styles/tokens.css": cleanTokens,
		"src/components/ui/dialog.tsx": `<div className="fixed z-(--z-dialog)" />`,
		"src/components/ui/alert-dialog.tsx": `<div className="fixed z-(--z-dialog)" />`,
		"src/components/ui/sheet.tsx": `<div className="fixed z-(--z-sheet)" />`,
		"src/components/ui/select.tsx": `<div className="isolate z-(--z-menu)" />`,
		"src/components/ui/dropdown-menu.tsx": `<div className="isolate z-(--z-menu)" />`,
		"src/components/ui/popover.tsx": `<div className="isolate z-(--z-menu)" />`,
		"src/components/ui/tooltip.tsx": `<div className="isolate z-(--z-menu)" />`,
		"src/components/ui/toast.tsx": `<div className="fixed z-(--z-toast)" />`,
		"src/workspace/WorkspaceLayout.tsx": `<a className="z-(--z-skip)" />`,
		"src/app/GuestFrame.tsx": `<div className="z-(--z-guest)" />`,
		"src/pages/accounts/AccountDetailPage.tsx": `<div className="z-(--z-local)" />`,
	});
}

describe("layer scale", () => {
	it("accepts one documented scale with every surface on it", () => {
		expect(layerScaleWarnings(cleanFiles())).toEqual([]);
	});

	it("rejects rungs out of stacking order", () => {
		const swapped = cleanFiles();
		swapped.set(
			"src/styles/tokens.css",
			cleanTokens.replace("--z-dialog: 40;", "--z-dialog: 55;"),
		);
		const warnings = layerScaleWarnings(swapped);
		expect(warnings.some((warning) => warning.includes("order"))).toBe(true);
	});

	it("ignores test and spec files", () => {
		const withTests = cleanFiles();
		withTests.set(
			"src/components/ui/dialog.test.tsx",
			`<div className="fixed z-50" />`,
		);
		withTests.set(
			"src/components/ui/dialog.spec.tsx",
			`<div className="fixed z-50" />`,
		);
		expect(layerScaleWarnings(withTests)).toEqual([]);
	});

	it("does not count test files toward rung coverage", () => {
		const onlyInTests = files({
			"src/styles/tokens.css": cleanTokens,
			"src/components/ui/dialog.tsx": `<div className="fixed z-(--z-dialog)" />`,
			"src/components/ui/alert-dialog.tsx": `<div className="fixed z-(--z-dialog)" />`,
			"src/components/ui/sheet.tsx": `<div className="fixed z-(--z-sheet)" />`,
			"src/components/ui/select.tsx": `<div className="isolate z-(--z-menu)" />`,
			"src/components/ui/dropdown-menu.tsx": `<div className="isolate z-(--z-menu)" />`,
			"src/components/ui/popover.tsx": `<div className="isolate z-(--z-menu)" />`,
			"src/components/ui/tooltip.tsx": `<div className="isolate z-(--z-menu)" />`,
			"src/components/ui/toast.tsx": `<div className="fixed z-(--z-toast)" />`,
			"src/workspace/WorkspaceLayout.tsx": `<a className="z-(--z-skip)" />`,
			"src/app/GuestFrame.tsx": `<div className="z-(--z-guest)" />`,
			"src/pages/accounts/AccountDetailPage.test.tsx": `<div className="z-(--z-local)" />`,
		});
		const warnings = layerScaleWarnings(onlyInTests);
		expect(warnings.some((warning) => warning.includes("--z-local"))).toBe(
			true,
		);
	});

	it("strips comments before checking for bare z-50 and rung usage", () => {
		const commented = cleanFiles();
		commented.set(
			"src/components/ui/dialog.tsx",
			`/* z-50 hard-coded before */ <div className="fixed z-(--z-dialog)" />`,
		);
		// A rung referenced only inside a comment does not count as used.
		commented.set(
			"src/pages/accounts/AccountDetailPage.tsx",
			`// z-(--z-local) <div />`,
		);
		const warnings = layerScaleWarnings(commented);
		expect(warnings.some((warning) => warning.includes("z-50"))).toBe(false);
		expect(warnings.some((warning) => warning.includes("--z-local"))).toBe(
			true,
		);
	});

	it("rejects a missing rung", () => {
		const missing = cleanFiles();
		missing.set(
			"src/styles/tokens.css",
			cleanTokens.replace("--z-menu: 50;\n", ""),
		);
		const warnings = layerScaleWarnings(missing);
		expect(warnings.some((warning) => warning.includes("--z-menu"))).toBe(true);
	});

	it("rejects a surface off its rung or on a bare z-50", () => {
		const offRung = cleanFiles();
		offRung.set(
			"src/components/ui/sheet.tsx",
			`<div className="fixed z-50" />`,
		);
		const warnings = layerScaleWarnings(offRung);
		expect(
			warnings.some(
				(warning) =>
					warning.includes("sheet.tsx") && warning.includes("--z-sheet"),
			),
		).toBe(true);
		expect(
			warnings.some(
				(warning) => warning.includes("sheet.tsx") && warning.includes("z-50"),
			),
		).toBe(true);
	});

	it("rejects a rung no surface references", () => {
		const unused = cleanFiles();
		unused.delete("src/pages/accounts/AccountDetailPage.tsx");
		const warnings = layerScaleWarnings(unused);
		expect(
			warnings.some(
				(warning) =>
					warning.includes("--z-local") && warning.includes("no surface"),
			),
		).toBe(true);
	});

	it("still rejects private class selectors", () => {
		expect(
			designSystemWarnings("src/Example.tsx", `<div className="[&_.x]:p-0" />`),
		).toHaveLength(1);
	});
});
