import { cn } from "@/lib/utils.ts";

/**
 * Loading shape. Pass `label` for the one announcement of a loading region:
 * it renders a single visually hidden status text while the pulse shape
 * itself stays hidden from assistive technology. Multi-shape regions label
 * one skeleton and leave the rest bare so the region announces once.
 */
function Skeleton({
	className,
	label,
	...props
}: React.ComponentProps<"div"> & { label?: string }) {
	return (
		<>
			{label !== undefined && (
				<p role="status" className="sr-only">
					{label}
				</p>
			)}
			<div
				data-slot="skeleton"
				className={cn(
					"motion-safe:animate-pulse rounded-md bg-muted",
					className,
				)}
				{...props}
				aria-hidden="true"
			/>
		</>
	);
}

export { Skeleton };
