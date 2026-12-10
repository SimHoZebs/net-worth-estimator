import type { ComponentProps } from "react";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/lib/utils.ts";

/**
 * Lift one nested interactive element above a stretched-open hit area so
 * it keeps its own clicks. Apply only to the interactive element itself:
 * a wrapper holding plain content must stay static so text clicks fall
 * through to the stretched area, with interactive descendants lifted
 * individually instead.
 */
export const aboveStretchedOpenClassName = "relative z-10";

/**
 * The one whole-row or whole-card open action. The button stays statically
 * positioned in flow holding the visible label content; its ::after
 * stretches the hit area over the nearest positioned ancestor (the row or
 * card), so the surface needs `relative`. The button itself never becomes
 * a containing block (the press translate is suppressed), nested
 * interactives are lifted individually with `aboveStretchedOpenClassName`, and the focus
 * ring draws on the stretched area so it outlines the whole row or card.
 */
export function StretchedOpenButton({
	className,
	...props
}: ComponentProps<typeof Button>) {
	return (
		<Button
			data-row-open
			variant="ghost"
			{...props}
			className={cn(
				"h-auto w-full justify-start rounded-[inherit] p-0 text-left font-normal focus-visible:border-transparent focus-visible:ring-0 active:translate-none! focus-visible:after:ring-[3px] focus-visible:after:ring-ring/50 focus-visible:after:ring-inset after:absolute after:inset-0 after:z-1 after:rounded-[inherit]",
				className,
			)}
		/>
	);
}
