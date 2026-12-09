import type { ComponentType } from "react";
import { FundingGapsCard } from "@/components/funding/FundingGapsCard.tsx";
import type { EvaluationCardProps } from "@/components/evaluationCard.ts";
import type { EvaluationKind } from "@/api/contracts.ts";
import { CycleFulfillmentCard } from "@/pages/evaluations/CycleFulfillmentCard.tsx";
import { EvaluationCard } from "@/pages/evaluations/EvaluationCard.tsx";
import { FinancialIndependenceCard } from "@/pages/evaluations/FinancialIndependenceCard.tsx";

/**
 * The one evaluation card registry, keyed by backend evaluation kind.
 * Net-worth threshold and account balance share the reached-date card.
 */
export const EVAL_CARD_REGISTRY: Record<
	EvaluationKind,
	ComponentType<EvaluationCardProps>
> = {
	netWorthThreshold: EvaluationCard,
	accountBalance: EvaluationCard,
	transactionFulfillment: FundingGapsCard,
	financialIndependence: (props: EvaluationCardProps) => (
		<FinancialIndependenceCard
			item={props.item}
			pin={props.pin}
			range={
				props.range?.financialIndependence?.[
					props.item.evaluation.instanceId
				] ?? null
			}
		/>
	),
	cycleFulfillment: CycleFulfillmentCard,
};

/** Render one evaluation display row through its kind's card. */
export function EvaluationCardForItem(props: EvaluationCardProps) {
	const Card = EVAL_CARD_REGISTRY[props.item.evaluation.kind];
	return <Card {...props} />;
}
