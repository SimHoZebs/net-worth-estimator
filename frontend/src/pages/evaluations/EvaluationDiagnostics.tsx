import { TriangleAlert } from "lucide-react";
import type { EvaluationDiagnostic } from "@/api/contracts.ts";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert.tsx";

/** Resolved related account names the message does not already name. Raw
 * IDs are never appended: the backend message usually names the account
 * itself, and an unresolved ID only duplicates it. */
export function relatedAccountNames(
	diagnostic: EvaluationDiagnostic,
	accountNames?: Record<string, string>,
): string[] {
	const names = (diagnostic.relatedAccountIds ?? []).flatMap((id) => {
		const name = accountNames?.[id];
		return name && !diagnostic.message.includes(name) ? [name] : [];
	});
	return [...new Set(names)];
}

type DiagnosticListProps = {
	diagnostics: EvaluationDiagnostic[];
	accountNames?: Record<string, string>;
	/** Display text for one diagnostic, for surfaces that word a code themselves. */
	messageFor?: (diagnostic: EvaluationDiagnostic) => string;
};

/** Shared diagnostic list rendering for the evaluation cards and the
 * financial independence modal. Related accounts append as resolved
 * names only. Related transactions never append: producers emit their
 * ids only for transactions absent from the model, so no name can
 * resolve and raw ids must not render. */
export function DiagnosticList({
	diagnostics,
	accountNames,
	messageFor,
}: DiagnosticListProps) {
	return (
		<ul className="mt-1 mb-0 pl-4 text-xs">
			{diagnostics.map((diagnostic, index) => {
				const names = relatedAccountNames(diagnostic, accountNames);
				return (
					<li key={`${diagnostic.code}-${index}`}>
						{messageFor ? messageFor(diagnostic) : diagnostic.message}
						{names.length ? ` ${names.join(", ")}` : ""}
					</li>
				);
			})}
		</ul>
	);
}

/** Envelope diagnostics on every evaluation card, the way the financial
 * independence modal lists them. Warning and error diagnostics render;
 * related accounts resolve to names, as in the modal. */
export function EvaluationDiagnostics({
	diagnostics,
	accountNames,
}: {
	diagnostics: EvaluationDiagnostic[];
	accountNames?: Record<string, string>;
}) {
	const issues = diagnostics.filter(
		(diagnostic) =>
			diagnostic.severity === "warning" || diagnostic.severity === "error",
	);
	if (!issues.length) return null;
	return (
		<Alert variant="warning">
			<TriangleAlert size={14} aria-hidden="true" />
			<AlertTitle>
				{issues.length} source or configuration{" "}
				{issues.length === 1 ? "issue" : "issues"}
			</AlertTitle>
			<AlertDescription>
				<DiagnosticList diagnostics={issues} accountNames={accountNames} />
			</AlertDescription>
		</Alert>
	);
}
