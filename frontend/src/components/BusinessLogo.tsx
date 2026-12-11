import { useState, type ComponentProps, type ReactNode } from "react";
import { cn } from "@/lib/utils.ts";
import { businessLogoURL } from "../lib/businessLogos.ts";

/**
 * Decorative business mark with the caller's generic glyph as its loading and
 * error fallback. Callers supply the badge's color, shape, and minimum size
 * through fallbackClassName, which wraps only the generic glyph: a loaded
 * logo renders bare, with no badge padding. The image is sized by height so
 * a wide wordmark keeps its aspect ratio and paints at the full icon height.
 */
export function BusinessLogo({
	businessKey,
	fallback,
	size,
	onLightSurface = false,
	className,
	fallbackClassName,
	...props
}: {
	businessKey?: string | null;
	fallback: ReactNode;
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
			className={cn(
				"grid shrink-0 place-items-center",
				businessKey ? "relative" : undefined,
				className,
				showLogo ? undefined : fallbackClassName,
			)}
		>
			{businessKey && logoURL && status !== "failed" ? (
				<img
					src={logoURL}
					alt=""
					aria-hidden="true"
					style={{ height: size, width: "auto" }}
					className={cn(
						"object-contain",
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
