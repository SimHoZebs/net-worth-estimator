import { expect, it } from "vitest";
import { routes } from "./generated/endpoints.ts";

const networkNames = new Set([
	"fetch",
	"XMLHttpRequest",
	"EventSource",
	"WebSocket",
]);

// Keywords after which an expression (possibly a regex literal) follows, so
// a slash cannot be division.
const nonEndingKeywords = new Set([
	"await",
	"case",
	"delete",
	"do",
	"else",
	"in",
	"instanceof",
	"new",
	"of",
	"return",
	"throw",
	"typeof",
	"void",
	"yield",
]);

// Keywords whose parenthesized group is a condition, not call arguments: a
// slash after the closing paren starts a regex, not a division.
const controlKeywords = new Set([
	"catch",
	"for",
	"if",
	"switch",
	"while",
	"with",
]);

// A token scan instead of a TypeScript parse: identifiers in code count, and
// comments, strings, and template text do not. Interpolations scan as code,
// and a slash starts a regex unless the previous token can end an expression.
function networkReferences(source: string): string[] {
	const found: string[] = [];
	const state = { index: 0 };
	scanCode(source, state, null, found);
	return found;
}

function isIdentifierStart(char: string): boolean {
	return (
		(char >= "a" && char <= "z") ||
		(char >= "A" && char <= "Z") ||
		char === "_" ||
		char === "$"
	);
}

function isIdentifierPart(char: string): boolean {
	return isIdentifierStart(char) || (char >= "0" && char <= "9");
}

function isDigit(char: string): boolean {
	return char >= "0" && char <= "9";
}

function isWhitespace(char: string): boolean {
	return (
		char === " " ||
		char === "\t" ||
		char === "\n" ||
		char === "\r" ||
		char === "\v" ||
		char === "\f"
	);
}

function skipLineComment(source: string, state: { index: number }): void {
	while (state.index < source.length && source[state.index] !== "\n")
		state.index++;
}

function skipBlockComment(source: string, state: { index: number }): void {
	state.index += 2;
	while (state.index < source.length) {
		if (source[state.index] === "*" && source[state.index + 1] === "/") {
			state.index += 2;
			return;
		}
		state.index++;
	}
}

function skipString(
	source: string,
	state: { index: number },
	quote: string,
): void {
	state.index++;
	while (state.index < source.length) {
		const char = source[state.index]!;
		if (char === "\\") {
			state.index += 2;
			continue;
		}
		state.index++;
		if (char === quote) return;
	}
}

function skipRegex(source: string, state: { index: number }): void {
	state.index++;
	let inClass = false;
	while (state.index < source.length) {
		const char = source[state.index]!;
		if (char === "\\") {
			state.index += 2;
			continue;
		}
		if (char === "[") inClass = true;
		else if (char === "]") inClass = false;
		else if (char === "/" && !inClass) {
			state.index++;
			return;
		} else if (char === "\n") return;
		state.index++;
	}
}

function scanTemplate(
	source: string,
	state: { index: number },
	found: string[],
): void {
	state.index++;
	while (state.index < source.length) {
		const char = source[state.index]!;
		if (char === "\\") {
			state.index += 2;
			continue;
		}
		if (char === "`") {
			state.index++;
			return;
		}
		if (char === "$" && source[state.index + 1] === "{") {
			state.index += 2;
			scanCode(source, state, "}", found);
			continue;
		}
		state.index++;
	}
}

// Scan code until the terminator at brace depth zero (or end of input when
// the terminator is null), collecting network-global identifiers.
function scanCode(
	source: string,
	state: { index: number },
	terminator: string | null,
	found: string[],
): void {
	let depth = 0;
	const controlParens: boolean[] = [];
	// A slash starts a regex unless the previous token can end an expression.
	let expressionEnd = false;
	let prevWord = "";
	while (state.index < source.length) {
		const char = source[state.index]!;
		if (terminator !== null && char === terminator && depth === 0) {
			state.index++;
			return;
		}
		if (char === "{" || char === "[") {
			depth++;
			expressionEnd = false;
			prevWord = "";
			state.index++;
			continue;
		}
		if (char === "(") {
			controlParens.push(controlKeywords.has(prevWord));
			prevWord = "";
			depth++;
			expressionEnd = false;
			state.index++;
			continue;
		}
		if (char === "}" || char === ")" || char === "]") {
			if (depth > 0) depth--;
			expressionEnd =
				char === ")" ? controlParens.pop() !== true : char !== "}";
			prevWord = "";
			state.index++;
			continue;
		}
		if (isWhitespace(char)) {
			state.index++;
			continue;
		}
		if (char === ";" || char === ",") {
			expressionEnd = false;
			prevWord = "";
			state.index++;
			continue;
		}
		if (char === "/" && source[state.index + 1] === "/") {
			skipLineComment(source, state);
			continue;
		}
		if (char === "/" && source[state.index + 1] === "*") {
			skipBlockComment(source, state);
			continue;
		}
		if (char === "'" || char === '"') {
			skipString(source, state, char);
			expressionEnd = true;
			prevWord = "";
			continue;
		}
		if (char === "`") {
			scanTemplate(source, state, found);
			expressionEnd = true;
			prevWord = "";
			continue;
		}
		if (char === "#") {
			// Private identifiers never match the globals below.
			state.index++;
			while (
				state.index < source.length &&
				isIdentifierPart(source[state.index]!)
			)
				state.index++;
			expressionEnd = true;
			prevWord = "";
			continue;
		}
		if (isIdentifierStart(char)) {
			let word = "";
			while (
				state.index < source.length &&
				isIdentifierPart(source[state.index]!)
			) {
				word += source[state.index];
				state.index++;
			}
			// Object keys such as a query option's `fetch:` are not network
			// references, and neither are property reads like `client.fetch`.
			let next = state.index;
			while (next < source.length && isWhitespace(source[next]!)) next++;
			const key = source[next] === ":";
			const property = state.index > 0 && source[state.index - 1] === ".";
			if (networkNames.has(word) && !key && !property) found.push(word);
			expressionEnd = !nonEndingKeywords.has(word);
			prevWord = word;
			continue;
		}
		if (
			isDigit(char) ||
			(char === "." && isDigit(source[state.index + 1] ?? ""))
		) {
			while (
				state.index < source.length &&
				(isIdentifierPart(source[state.index]!) || source[state.index] === ".")
			)
				state.index++;
			expressionEnd = true;
			prevWord = "";
			continue;
		}
		if (
			(char === "+" && source[state.index + 1] === "+") ||
			(char === "-" && source[state.index + 1] === "-")
		) {
			// Postfix update continues the expression; a prefix one takes an
			// operand, but no valid code puts a regex there anyway.
			expressionEnd = true;
			prevWord = "";
			state.index += 2;
			continue;
		}
		if (char === "/") {
			if (expressionEnd) {
				expressionEnd = false;
				prevWord = "";
				state.index++;
			} else {
				skipRegex(source, state);
				expressionEnd = true;
				prevWord = "";
			}
			continue;
		}
		expressionEnd = false;
		prevWord = "";
		state.index++;
	}
}

it("keeps application network transport inside the Orval mutator", () => {
	const sources = import.meta.glob<string>("../**/*.{ts,tsx}", {
		query: "?raw",
		import: "default",
		eager: true,
	});
	const violations: string[] = [];
	for (const [path, source] of Object.entries(sources)) {
		if (
			/\/(generated|mocks)\//.test(path) ||
			/\.(test|spec)\.tsx?$/.test(path) ||
			// This helper calls an injected `fetch` callback; it never reaches
			// a network global itself.
			path === "../state/scopedState.ts" ||
			["../api/waypoint-fetch.ts", "./waypoint-fetch.ts"].includes(path)
		)
			continue;
		for (const reference of networkReferences(source))
			violations.push(`${path}: ${reference}`);
	}
	expect(violations).toEqual([]);
});

it("keeps every route-table operation in the OpenAPI contract", () => {
	const sources = import.meta.glob<string>("../../openapi.snapshot.json", {
		query: "?raw",
		import: "default",
		eager: true,
	});
	const raw = Object.values(sources)[0];
	if (!raw) throw new Error("frontend/openapi.snapshot.json is missing");
	const snapshot = JSON.parse(raw) as {
		paths: Record<string, Record<string, unknown>>;
	};
	// Unused operations and routes served by the handwritten Groups, Inbox, or
	// sharing clients stay in OpenAPI without a generated route-table entry.
	const handDescribed = new Set([
		"get /v1/assets/business-logos/{key}",
		"get /v1/assets/business-logos/{key}/{version}",
		"get /v1/financial-model",
		"get /v1/integrations/gmail/callback",
		"get /v1/groups",
		"post /v1/groups",
		"get /v1/groups/{groupId}",
		"patch /v1/groups/{groupId}",
		"delete /v1/groups/{groupId}",
		"post /v1/groups/{groupId}/leave",
		"get /v1/groups/{groupId}/invites",
		"post /v1/groups/{groupId}/invites",
		"delete /v1/groups/{groupId}/invites/{inviteId}",
		"get /v1/groups/{groupId}/members",
		"patch /v1/groups/{groupId}/members/{accountId}",
		"delete /v1/groups/{groupId}/members/{accountId}",
		"post /v1/invites/accept",
		"get /v1/shared/policies/{groupId}",
		"put /v1/shared/policies/{groupId}",
		"post /v1/shared/policies/{groupId}/preview",
		"get /v1/shared/grants",
		"post /v1/shared/grants",
		"delete /v1/shared/grants",
		"post /v1/shared/exclusions",
		"delete /v1/shared/exclusions",
		"get /v1/shared/transactions",
		"get /v1/shared/transactions/{ownerKind}/{ownerHash}/{transactionId}",
		"post /v1/shared/copies",
		"get /v1/shared/groups/{groupId}/feed",
		"post /v1/groups/{groupId}/card-total-shares",
		"get /v1/groups/{groupId}/card-total-shares",
		"delete /v1/groups/{groupId}/card-total-shares/{shareId}",
		"get /v1/shared/card-totals",
		"get /v1/inbox",
		"post /v1/inbox/shares/accept",
		"post /v1/inbox/shares/decline",
		"post /v1/inbox/shares/dismiss",
		"post /v1/inbox/shares/read",
		"post /v1/auth/device/start",
		"post /v1/auth/device/poll",
		"post /v1/auth/device/refresh",
	]);
	const documented = new Set<string>();
	const failures: string[] = [];
	for (const [operation, route] of Object.entries(routes)) {
		const method = route.method.toLowerCase();
		const key = `${method} ${route.path}`;
		if (
			!(route.path in snapshot.paths) ||
			!(method in snapshot.paths[route.path]!)
		)
			failures.push(`${operation}: ${key}`);
		documented.add(key);
	}
	for (const [path, methods] of Object.entries(snapshot.paths)) {
		for (const method of Object.keys(methods)) {
			const key = `${method} ${path}`;
			if (!documented.has(key) && !handDescribed.has(key))
				failures.push(`contract only: ${key}`);
		}
	}
	expect(failures).toEqual([]);
});
