import * as React from "react";
import { cn } from "@/lib/utils.ts";

const SCROLL_SLOP = 1;

function Table({
	className,
	containerClassName,
	containerProps,
	...props
}: React.ComponentProps<"table"> & {
	containerClassName?: string;
	containerProps?: Omit<
		React.ComponentProps<"div">,
		"className" | "ref" | "tabIndex"
	>;
}) {
	// A scroll region must accept focus so keyboard users can pan the
	// table, but an always-focusable container adds a dead tab stop when
	// nothing overflows. Overflow uses the same edge test as the swipe
	// arbitration (scrollWidth past clientWidth plus slop) and re-measures
	// on resize.
	const containerRef = React.useRef<HTMLDivElement>(null);
	const [overflows, setOverflows] = React.useState(false);
	React.useEffect(() => {
		const node = containerRef.current;
		if (!node) return;
		const measure = () => {
			const horizontal = getComputedStyle(node).overflowX;
			const scrollable = horizontal === "auto" || horizontal === "scroll";
			setOverflows(
				scrollable && node.scrollWidth > node.clientWidth + SCROLL_SLOP,
			);
		};
		measure();
		if (typeof ResizeObserver === "undefined") return;
		const observer = new ResizeObserver(measure);
		observer.observe(node);
		return () => observer.disconnect();
	}, []);
	return (
		<div
			{...containerProps}
			data-slot="table-container"
			ref={containerRef}
			className={cn("relative w-full overflow-x-auto", containerClassName)}
			// oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- A scroll region must accept focus so keyboard users can pan the table.
			tabIndex={overflows ? 0 : undefined}
		>
			<table
				data-slot="table"
				className={cn("w-full caption-bottom text-sm", className)}
				{...props}
			/>
		</div>
	);
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
	return (
		<thead
			data-slot="table-header"
			className={cn("[&_tr]:border-b", className)}
			{...props}
		/>
	);
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
	return (
		<tbody
			data-slot="table-body"
			className={cn("[&_tr:last-child]:border-0", className)}
			{...props}
		/>
	);
}

function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
	return (
		<tr
			data-slot="table-row"
			className={cn(
				"border-b transition-colors hover:bg-muted/50 has-aria-expanded:bg-muted/50 data-[state=selected]:bg-muted",
				className,
			)}
			{...props}
		/>
	);
}

function TableHead({ className, ...props }: React.ComponentProps<"th">) {
	return (
		<th
			data-slot="table-head"
			className={cn(
				"h-10 px-2 text-left align-middle font-medium whitespace-nowrap text-foreground [&:has([role=checkbox])]:pr-0",
				className,
			)}
			{...props}
		/>
	);
}

function TableCell({ className, ...props }: React.ComponentProps<"td">) {
	return (
		<td
			data-slot="table-cell"
			className={cn(
				"p-2 align-middle whitespace-nowrap [&:has([role=checkbox])]:pr-0",
				className,
			)}
			{...props}
		/>
	);
}

function TableCaption({
	className,
	...props
}: React.ComponentProps<"caption">) {
	return (
		<caption
			data-slot="table-caption"
			className={cn("mt-4 text-sm text-muted-foreground", className)}
			{...props}
		/>
	);
}

export {
	Table,
	TableHeader,
	TableBody,
	TableHead,
	TableRow,
	TableCell,
	TableCaption,
};
