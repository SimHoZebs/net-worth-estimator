import {
	useState,
	type ComponentProps,
	type CSSProperties,
	type ReactNode,
} from "react";
import { cn } from "@/lib/utils.ts";
import { businessLogoURL } from "../lib/businessLogos.ts";
import { cssVariables } from "./cssVariables.ts";

/**
 * Decorative business mark with the caller's generic glyph as its loading and
 * error fallback. `size` is the one fixed square box (in px) the wrapper
 * occupies in every state: no-key, loading, failed, and loaded. A loaded
 * logo is contained inside that box and never grows past it, whatever its
 * aspect ratio; the fallback glyph is scaled to a fixed fraction of the
 * same box, so callers pass a bare icon node with no pixel size of its own.
 * Callers supply badge chrome (color, shape, border) through
 * fallbackClassName, which wraps only the generic glyph; it carries no
 * sizing. A caller size utility in className still wins over the box class
 * (see cn order below), so a slot can choose a different single box.
 */
export function BusinessLogo({
	businessKey,
	fallback,
	size,
	onLightSurface = false,
	className,
	fallbackClassName,
	style,
	...props
}: {
	businessKey?: string | null;
	fallback: ReactNode;
	/** The single fixed square box size in px, identical in every state. */
	size: number;
	onLightSurface?: boolean;
	/** Badge chrome applied to the wrapper only while the fallback shows. */
	fallbackClassName?: string;
} & ComponentProps<"span">) {
	const logoURL = businessLogoURL(businessKey);
	// A key change starts a fresh load: both outcomes are tagged with the key
	// they belong to, so an old failure never hides a newly recognized logo.
	const [assetState, setAssetState] = useState<{
		key: string;
		status: "loaded" | "failed";
	} | null>(null);
	const status =
		businessKey && assetState?.key === businessKey
			? assetState.status
			: "loading";
	const showLogo = Boolean(businessKey) && status === "loaded";
	return (
		<span
			{...props}
			style={
				{
					...style,
					...cssVariables({ "--business-logo-size": `${size}px` }),
				} as CSSProperties
			}
			className={cn(
				// Direct svg children (the fallback glyph) take 55% of the box;
				// any other child is only contained within it. The loaded img
				// gets the same containment from its own classes.
				"grid shrink-0 place-items-center size-(--business-logo-size) [&>*]:max-h-full [&>*]:max-w-full [&>svg]:size-[55%]",
				businessKey ? "relative" : undefined,
				showLogo ? undefined : fallbackClassName,
				className,
			)}
		>
			{businessKey && logoURL && status !== "failed" ? (
				<img
					src={logoURL}
					alt=""
					aria-hidden="true"
					className={cn(
						"h-auto w-auto max-h-full max-w-full object-contain",
						onLightSurface ? "dark:rounded-sm dark:bg-white" : "dark:invert",
						showLogo ? undefined : "pointer-events-none absolute opacity-0",
					)}
					onLoad={() => setAssetState({ key: businessKey, status: "loaded" })}
					onError={() => setAssetState({ key: businessKey, status: "failed" })}
				/>
			) : null}
			{showLogo ? null : fallback}
		</span>
	);
}
