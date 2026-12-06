import { TriangleAlert } from "lucide-react";
import type { EvaluationDiagnostic } from "@/api/contracts.ts";

/** Resolved related account names the message does not already name. Raw
 * IDs are never appended: the backend message usually names the account
 * itself, and an unresolved ID only duplicates it. */
function relatedAccountNames(
	diagnostic: EvaluationDiagnostic,
	accountNames?: Record<string, string>,
): string[] {
	const names = (diagnostic.relatedAccountIds ?? []).flatMap((id) => {
		const name = accountNames?.[id];
		return name && !diagnostic.message.includes(name) ? [name] : [];
	});
	return [...new Set(names)];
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
		<div className="rounded-xl border border-warning-border bg-warning-bg p-3 text-xs text-warning-text">
			<p className="m-0 flex items-center gap-1 font-semibold">
				<TriangleAlert size={14} aria-hidden="true" />
				{issues.length} source or configuration{" "}
				{issues.length === 1 ? "issue" : "issues"}
			</p>
			<ul className="mt-2 mb-0 pl-4">
				{issues.map((diagnostic, index) => {
					const names = relatedAccountNames(diagnostic, accountNames);
					return (
						<li key={`${diagnostic.code}-${index}`}>
							{diagnostic.message}
							{names.length ? ` ${names.join(", ")}` : ""}
							{diagnostic.relatedTransactionIds?.length
								? ` Transactions: ${diagnostic.relatedTransactionIds.join(", ")}`
								: ""}
						</li>
					);
				})}
			</ul>
		</div>
	);
}
