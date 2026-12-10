import { Suspense, lazy, useContext, useState, type ReactNode } from "react";
import type { FinancialProfile } from "@/api/contracts.ts";
import { useFinancialProfile } from "@/state/useFinancialProfile.ts";
import { useUserReadOnly } from "@/state/useUserScope.ts";
import { SessionContext } from "./sessionContext.ts";

type Phase = "step1" | "step2" | "done";

export type FinancialProfileOnboardingStatus = "pending" | "onboarding" | "app";

export interface FinancialProfileOnboardingState {
	status: FinancialProfileOnboardingStatus;
	/** True while the takeover replaces the app shell: pending or onboarding. */
	open: boolean;
	element: ReactNode;
}

const onboardingFallback = (
	<main className="min-h-dvh bg-background" aria-hidden="true" />
);

// The page UI (profile form, city combobox, bank sync) is interaction-only
// for a one-time gate: keep it out of the entry chunk and fetch it only when
// the gate opens. While it loads, the fallback frame keeps the takeover in
// place so the app shell never flashes underneath.
const FinancialProfileOnboardingPage = lazy(() =>
	import("./FinancialProfileOnboardingPage.tsx").then((module) => ({
		default: module.FinancialProfileOnboardingPage,
	})),
);

/**
 * One-time two-step onboarding (About you, then Connect a bank) for an
 * authenticated, allowed, writable session whose financial profile has no
 * onboarding stamp yet. Step 1 saving or skipping stamps `onboardedAt` on
 * the server, so a reload never reopens onboarding.
 *
 * The gate is three-state. While an eligible session's profile query is
 * still pending for the current scope the gate is undecided (`pending`)
 * and the caller must hold the neutral fallback frame as its takeover
 * instead of the app shell, so the shell never flashes underneath and is
 * never detached mid-interaction when the answer arrives. A missing
 * stamp then opens onboarding (`onboarding`); a stamp, a profile load
 * error, or any ineligible session (guest, read-only, denied, or
 * unauthenticated) resolves straight to the app (`app`). The caller keeps
 * its layout mounted once and switches only its content while the status
 * is not `app`.
 */
export function useFinancialProfileOnboarding(): FinancialProfileOnboardingState {
	const context = useContext(SessionContext);
	const session = context?.session ?? null;
	const readOnly = useUserReadOnly();
	const financial = useFinancialProfile(session);
	const phaseKey = `${financial.scopeKey}:${session?.user.subject ?? ""}:${session?.resource.id ?? ""}`;
	const [phaseState, setPhaseState] = useState<{
		key: string;
		phase: Phase;
	} | null>(null);
	const phase = phaseState?.key === phaseKey ? phaseState.phase : "step1";
	const [connected, setConnected] = useState(false);

	function setPhase(next: Phase) {
		if (next === "step2") setConnected(false);
		setPhaseState({ key: phaseKey, phase: next });
	}

	const view = financial.query.data;
	// Gate candidates are the sessions onboarding could ever open for. The
	// profile query may still be disabled while its scope settles
	// (`isEnabled === false`); that query is pending for the current scope
	// too, so it stays undecided rather than flashing the shell. A load
	// error is not pending: it decides for the app below.
	const gateCandidate =
		session?.authenticated === true && session.allowed && !readOnly;
	const undecided =
		gateCandidate && financial.query.isPending && !financial.query.isError;
	const eligible =
		gateCandidate && financial.query.isSuccess && view !== undefined;
	const showStep1 =
		eligible && phase === "step1" && view.profile.onboardedAt === null;
	const showStep2 = eligible && phase === "step2";
	const onboarding = showStep1 || showStep2;
	const status: FinancialProfileOnboardingStatus = onboarding
		? "onboarding"
		: undecided
			? "pending"
			: "app";

	let element: ReactNode = null;
	if (status === "pending") {
		element = onboardingFallback;
	} else if (onboarding && view !== undefined) {
		const currentView = view;

		async function stampAndContinue(profile: FinancialProfile) {
			await financial.saveProfile({
				...profile,
				onboardedAt: new Date().toISOString(),
			});
			setPhase("step2");
		}

		function closeOnboarding() {
			setPhase("done");
		}

		element = (
			<Suspense fallback={onboardingFallback}>
				<FinancialProfileOnboardingPage
					step={showStep2 ? 2 : 1}
					focusKey={phaseKey}
					view={currentView}
					session={session}
					saving={financial.saving}
					connected={connected}
					onSubmit={stampAndContinue}
					onSkip={async () => {
						await stampAndContinue(currentView.profile);
					}}
					onConnected={() => {
						setConnected(true);
					}}
					onClose={closeOnboarding}
				/>
			</Suspense>
		);
	}

	return { status, open: status !== "app", element };
}
