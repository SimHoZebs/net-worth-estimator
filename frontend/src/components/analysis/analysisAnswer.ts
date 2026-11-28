import type { AnalysisDuration } from "@/api/generated/model/analysisDuration.ts";

export type FindingAction = "confirm" | "reject";

/** The identity fields every finding-backed answer carries. */
export type AnswerTarget = {
	id: string;
	runId: string;
	feedbackRevision: number;
};

/** One payload shape for confirm/reject answers across every review surface. */
export function answerInput(target: AnswerTarget, action: FindingAction) {
	return {
		id: target.id,
		input: {
			requestId: crypto.randomUUID(),
			runId: target.runId,
			revision: target.feedbackRevision,
			action,
		},
	};
}

/** One payload shape for a confirmed plan's length. */
export function durationInput(
	target: AnswerTarget,
	duration: AnalysisDuration,
) {
	return {
		id: target.id,
		input: {
			requestId: crypto.randomUUID(),
			runId: target.runId,
			revision: target.feedbackRevision,
			action: "set-duration" as const,
			duration,
		},
	};
}

/**
 * Schedule focus after React commits the controls an answer reveals. Callers
 * pass the target; the helper owns only the timing, never the focus decision.
 */
export function focusAfterCommit(target: () => HTMLElement | null) {
	requestAnimationFrame(() => {
		const node = target();
		if (node?.isConnected && !node.matches(":disabled")) node.focus();
	});
}
