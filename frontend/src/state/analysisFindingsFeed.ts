import { useQuery } from "@tanstack/react-query";
import { listAnalysisFindings } from "@/api/generated/endpoints.ts";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { UserScopeError } from "@/api/scopedRequest.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { analysisFindingsKey } from "./analyses.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useUserScope } from "./useUserScope.ts";

/**
 * Walks every findings page so membership is complete regardless of page
 * boundaries. An account id narrows the feed through the endpoint's existing
 * `accountIds` filter; both variants live under the shared findings key so a
 * dismissal invalidates the account view and pattern review together.
 */
export function useAnalysisFindingsFeed({
	accountId,
	enabled = true,
}: {
	accountId?: string;
	enabled?: boolean;
} = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			queryKey:
				accountId === undefined
					? [...analysisFindingsKey(scope), "complete"]
					: [...analysisFindingsKey(scope), "account", accountId],
			enabled: enabled && scope.status === "ready",
			queryFn: async ({ signal }) => {
				const findings: AnalysisFinding[] = [];
				const seen = new Set<string>();
				let cursor = "";
				do {
					if (seen.has(cursor)) throw new Error("Findings cursor repeated");
					seen.add(cursor);
					const result = (
						await listAnalysisFindings(
							{ accountIds: accountId, cursor, limit: 100 },
							{ signal },
						)
					).data;
					if (scope !== getUserScope()) throw new UserScopeError();
					findings.push(...(result.findings ?? []));
					cursor = result.nextCursor ?? "";
				} while (cursor);
				return findings;
			},
			staleTime: 5_000,
			refetchInterval: 15_000,
		},
		serverQueryClient(),
	);
}
