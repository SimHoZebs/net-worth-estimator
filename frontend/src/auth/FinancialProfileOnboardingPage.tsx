import { useEffect, useRef } from "react";
import type {
	FinancialProfile,
	FinancialProfileView,
} from "@/api/contracts.ts";
import { Button } from "@/components/ui/button.tsx";
import { brandIcon, brandMark, brandPath } from "@/components/ui/brand.ts";
import { SyncOnboarding } from "@/pages/sources/SyncOnboarding.tsx";
import { FinancialProfileForm } from "./FinancialProfileForm.tsx";
import type { Session } from "./sessionContext.ts";

/**
 * The two-step onboarding page UI (About you, then Connect a bank). Lazy
 * loaded by `useFinancialProfileOnboarding` so the form, city combobox, and
 * bank sync panel stay out of the entry chunk; the gate hook stays eager and
 * decides whether this page replaces the app shell at all.
 */
export function FinancialProfileOnboardingPage({
	step,
	focusKey,
	view,
	session,
	saving,
	connected,
	onSubmit,
	onSkip,
	onConnected,
	onClose,
}: {
	step: 1 | 2;
	/** Changes with the onboarding scope so a scope switch refocuses the heading. */
	focusKey: string;
	view: FinancialProfileView;
	session: Session | null;
	saving: boolean;
	connected: boolean;
	onSubmit: (profile: FinancialProfile) => Promise<void>;
	onSkip: () => Promise<void>;
	onConnected: () => void;
	onClose: () => void;
}) {
	const headingRef = useRef<HTMLHeadingElement>(null);
	const showStep2 = step === 2;
	const heading = showStep2 ? "Connect a bank" : "About you";

	useEffect(() => {
		headingRef.current?.focus();
	}, [step, focusKey]);

	return (
		<main className="min-h-dvh bg-background px-4 py-8 text-foreground sm:px-6 sm:py-12">
			<div
				data-slot="onboarding-column"
				className="mx-auto flex w-full max-w-2xl flex-col"
			>
				<header className="flex flex-col items-center gap-3 text-center">
					<span className={brandMark} aria-hidden="true">
						<svg className={brandIcon} viewBox="0 0 32 32">
							<path d={brandPath} />
						</svg>
					</span>
					<p
						className="m-0 text-xs font-semibold tracking-widest text-muted-foreground uppercase"
						role="status"
					>
						Step {step} of 2
					</p>
				</header>

				<section
					className="mt-8 w-full"
					aria-labelledby="onboarding-step-heading"
				>
					<h1
						id="onboarding-step-heading"
						ref={headingRef}
						tabIndex={-1}
						className="m-0 text-center text-2xl font-semibold tracking-tight sm:text-3xl"
					>
						{heading}
					</h1>

					{showStep2 ? (
						<>
							<p className="mx-auto mt-4 max-w-lg text-center text-sm leading-relaxed text-muted-foreground">
								Connect a bank to import your accounts and estimate your income.
								You can also skip this and connect later from Configs.
							</p>
							<div className="mt-6">
								<SyncOnboarding onConnected={onConnected} />
							</div>
							<footer className="sticky bottom-0 z-10 mt-6 flex flex-wrap items-center justify-end gap-2 border-t border-border bg-background py-3">
								<Button
									variant={connected ? "secondary" : "default"}
									onClick={onClose}
								>
									Skip for now
								</Button>
								<Button
									variant={connected ? "default" : "secondary"}
									onClick={onClose}
								>
									Done
								</Button>
							</footer>
						</>
					) : (
						<>
							<p className="mx-auto mt-4 max-w-lg text-center text-sm leading-relaxed text-muted-foreground">
								Tell us a little about your situation. You can skip this and
								change it later in your account.
							</p>
							<div className="mt-6">
								<FinancialProfileForm
									view={view}
									session={session}
									saving={saving}
									submitLabel="Save & continue"
									onSubmit={onSubmit}
									onSkip={onSkip}
									actionsPlacement="sticky-footer"
								/>
							</div>
						</>
					)}
				</section>
			</div>
		</main>
	);
}
