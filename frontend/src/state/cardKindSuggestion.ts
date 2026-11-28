import { useMemo } from "react";
import type { AccountKind } from "@/api/contracts.ts";
import { UserScopeError } from "@/api/scopedRequest.ts";
import {
	CARD_KIND_SUGGESTION,
	cardKindFinding,
} from "@/domain/cardKindSuggestion.ts";
import { useDismissAnalysisFinding } from "./analyses.ts";
import { useAnalysisFindingsFeed } from "./analysisFindingsFeed.ts";
import { dismissKey, notifyError } from "./notifications.ts";

/**
 * Reads the account's card-kind finding from the account-scoped findings feed
 * and dismisses through the existing finding endpoint. An account already
 * marked as a card needs neither a request nor polling. No kind write lives
 * here: the suggestion only points the owner at the existing account type
 * picker.
 */
export function useCardKindSuggestion(
	accountId: string,
	currentKind: AccountKind,
) {
	const needsSuggestion = currentKind !== CARD_KIND_SUGGESTION;
	const query = useAnalysisFindingsFeed({
		accountId,
		enabled: needsSuggestion,
	});
	const dismiss = useDismissAnalysisFinding();
	const finding = useMemo(
		() => cardKindFinding(query.data ?? [], accountId, currentKind),
		[query.data, accountId, currentKind],
	);

	const dismissFinding = async (): Promise<boolean> => {
		if (!finding || dismiss.isPending) return false;
		try {
			await dismiss.mutateAsync({ id: finding.id, dismissed: true });
			dismissKey("card-kind-suggestion");
			return true;
		} catch (cause) {
			if (!(cause instanceof UserScopeError))
				notifyError(
					"card-kind-suggestion",
					"The suggestion could not be dismissed. Try again.",
				);
			return false;
		}
	};

	return {
		finding,
		loading: needsSuggestion && query.isPending,
		dismissing: dismiss.isPending,
		dismiss: dismissFinding,
	};
}
