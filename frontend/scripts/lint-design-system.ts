import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import postcss from "postcss";

/**
 * Check concrete style contracts, not React abstraction choices or layout.
 * Official shadcn primitives under src/components/ui/ are exempt: their
 * resets (input-group addon, checkbox field-label guard) are stock.
 * Genuine browser chrome (native select pickers) and chart texture CSS are
 * exempt by pattern, not by file.
 */

/**
 * Preset-ring suppression. Primitives own their focus rings; callers must
 * not switch them off. Stock primitives (src/components/ui/) carry their
 * own justified resets, and native picker chrome keeps its exception.
 */
const RING_SUPPRESSION_PATTERN = /focus-visible:ring-0/g;

function isUiPrimitive(path: string): boolean {
	return path.startsWith("src/components/ui/");
}

function isGenuineChromeException(source: string): boolean {
	return source.includes("::picker") || source.includes("appearance");
}

/** Strip line and block comments (incl. JSX) so lint checks scan code only. */
function stripComments(source: string): string {
	return source
		.replace(/\/\*[\s\S]*?\*\//g, "")
		.replace(/\{\s*\/\*[\s\S]*?\*\/\s*\}/g, "")
		.replace(/(^|[^:])\/\/[^\n]*/g, "$1");
}

function isTestOrSpec(path: string): boolean {
	return /\.(?:test|spec)\.|\.d\.ts$/.test(path);
}

export function layerScaleWarnings(files: Map<string, string>): string[] {
	const warnings: string[] = [];
	const order = ["local", "guest", "sheet", "dialog", "skip", "menu", "toast"];
	// Tests/specs and comments never count as surface usage or violations.
	const sources = new Map<string, string>(
		[...files]
			.filter(([path]) => !isTestOrSpec(path))
			.map(([path, source]) => [path, stripComments(source)]),
	);
	const tokens = sources.get("src/styles/tokens.css") ?? "";
	const values = new Map<string, number>();
	for (const rung of order) {
		const match = new RegExp(`--z-${rung}:\\s*(\\d+);`).exec(tokens);
		if (!match) {
			warnings.push(
				`src/styles/tokens.css: layer scale: missing --z-${rung} rung.`,
			);
			continue;
		}
		values.set(rung, Number(match[1]));
	}
	const ranked = order.map((rung) => values.get(rung));
	for (let index = 1; index < ranked.length; index += 1) {
		const previous = ranked[index - 1];
		const current = ranked[index];
		if (previous === undefined || current === undefined) break;
		if (!(current > previous)) {
			warnings.push(
				"src/styles/tokens.css: layer scale: rungs must order local < guest < sheet < dialog < skip < menu < toast.",
			);
			break;
		}
	}
	const surfaces: Array<{ file: string; rung: string }> = [
		{ file: "src/components/ui/dialog.tsx", rung: "dialog" },
		{ file: "src/components/ui/alert-dialog.tsx", rung: "dialog" },
		{ file: "src/components/ui/sheet.tsx", rung: "sheet" },
		{ file: "src/components/ui/select.tsx", rung: "menu" },
		{ file: "src/components/ui/dropdown-menu.tsx", rung: "menu" },
		{ file: "src/components/ui/popover.tsx", rung: "menu" },
		{ file: "src/components/ui/tooltip.tsx", rung: "menu" },
		{ file: "src/components/ui/toast.tsx", rung: "toast" },
	];
	for (const { file, rung } of surfaces) {
		const source = sources.get(file);
		if (source === undefined) {
			warnings.push(`${file}: layer scale: overlay surface is missing.`);
			continue;
		}
		if (!source.includes(`z-(--z-${rung})`)) {
			warnings.push(
				`${file}: layer scale: route this surface through z-(--z-${rung}).`,
			);
		}
		if (/z-50/.test(source)) {
			warnings.push(
				`${file}: layer scale: replace bare z-50 with the --z-${rung} token.`,
			);
		}
	}
	for (const rung of order) {
		const used = [...sources].some(
			([path, source]) =>
				/\.(?:css|tsx?)$/.test(path) && source.includes(`z-(--z-${rung})`),
		);
		if (!used) {
			warnings.push(
				`src/styles/tokens.css: layer scale: --z-${rung} is on no surface; delete the rung or document it.`,
			);
		}
	}
	return warnings;
}

export function designSystemWarnings(path: string, source: string): string[] {
	if (/\.(?:test|spec)\.|\.d\.ts$/.test(path)) return [];
	const warnings: string[] = [];
	const warn = (offset: number, message: string) => {
		const line = source.slice(0, offset).split("\n").length;
		warnings.push(`${path}:${line}: design-system: ${message}`);
	};
	if (path.endsWith(".css")) {
		if (!path.startsWith("src/styles/")) {
			postcss.parse(source, { from: path }).walkAtRules("apply", (rule) => {
				warn(
					rule.source?.start?.offset ?? 0,
					"Export a utility recipe instead of a component @apply selector API.",
				);
			});
		}
		return warnings;
	}
	if (!/\.tsx?$/.test(path)) return warnings;
	for (const match of source.matchAll(/\[[^\s"`]*\]/g)) {
		if (
			match[0].includes("&") &&
			/(?:^|[[&_:>(+~])\.[a-zA-Z][\w-]*/.test(match[0])
		)
			warn(
				match.index,
				"Use native state or an explicit component slot instead of a private class selector.",
			);
	}
	for (const match of source.matchAll(
		/\b(?:bg|text|border|fill|stroke|outline|ring|accent|from|via|to)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d+\b/g,
	)) {
		warn(
			match.index,
			"Use a semantic color token. Define palette choices in tokens.css or themes.css.",
		);
	}
	if (!isUiPrimitive(path) && !isGenuineChromeException(source)) {
		for (const match of source.matchAll(RING_SUPPRESSION_PATTERN)) {
			warn(
				match.index,
				"Preset-ring suppression. Primitives own their focus rings; do not switch them off in app scopes.",
			);
		}
	}
	return warnings;
}

if (import.meta.main) {
	const root = fileURLToPath(new URL("../src/", import.meta.url));
	const sources = new Map<string, string>();
	let count = 0;
	for (const path of readdirSync(root, {
		recursive: true,
		encoding: "utf8",
	}).sort()) {
		if (!/\.(?:css|tsx?)$/.test(path)) continue;
		const name = `src/${path.replaceAll("\\", "/")}`;
		const source = readFileSync(resolve(root, path), "utf8");
		sources.set(name, source);
		const warnings = designSystemWarnings(name, source);
		for (const warning of warnings) console.warn(warning);
		count += warnings.length;
	}
	const layerWarnings = layerScaleWarnings(sources);
	for (const warning of layerWarnings) console.warn(warning);
	count += layerWarnings.length;
	console.log(`Found ${count} design-system violation(s).`);
	if (count) process.exitCode = 1;
}
