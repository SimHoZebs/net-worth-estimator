import type {
	EvaluationDisplay,
	Projection,
	FinancialIndependenceRanges,
} from "../domain/result.ts";

export type EvaluationPin = {
	pinned: boolean;
	onPinChange: (() => void) | null;
	disabled?: boolean;
};

export interface EvaluationCardProps {
	item: EvaluationDisplay;
	projection?: Projection | null;
	pin?: EvaluationPin | null;
	range?: FinancialIndependenceRanges | null;
	onEdit?: () => void;
	onRemove?: () => void;
	pending?: boolean;
}
