import { useEffect, useRef, useState, type RefObject } from "react";

const SCROLL_SLOP = 1;

/**
 * Whether a horizontal scroll region currently overflows.
 *
 * A scroll region must accept focus so keyboard users can pan it, but an
 * always-focusable container adds a dead tab stop when nothing overflows.
 * Overflow uses the same edge test as the swipe arbitration (scrollWidth
 * past clientWidth plus slop) and re-measures on container resize, content
 * resize, window resize, and container DOM mutations, so content growing
 * after mount (or shrinking back) never leaves a stale measurement.
 *
 * Returns the container ref to attach to the scroll region and the
 * overflow flag; pass the inner content element's ref as `contentRef` when
 * the content can resize independently of the container. The content
 * element is expected inside the container: a mutation observer on the
 * container subtree re-observes `contentRef.current` when it mounts late
 * or is swapped (for example by key), and re-measures even when neither
 * the container nor the new content resizes at that moment.
 */
export function useScrollOverflow(contentRef?: RefObject<HTMLElement | null>) {
	const containerRef = useRef<HTMLDivElement>(null);
	const [overflows, setOverflows] = useState(false);
	useEffect(() => {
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
		window.addEventListener("resize", measure);
		let resizeObserver: ResizeObserver | undefined;
		let observedContent: HTMLElement | null = null;
		const syncContent = () => {
			const content = contentRef?.current ?? null;
			if (content === observedContent) return;
			if (resizeObserver && observedContent && observedContent !== node) {
				resizeObserver.unobserve(observedContent);
			}
			observedContent = content;
			if (resizeObserver && content && content !== node) {
				resizeObserver.observe(content);
			}
		};
		if (typeof ResizeObserver !== "undefined") {
			resizeObserver = new ResizeObserver(measure);
			resizeObserver.observe(node);
			syncContent();
		}
		let mutationObserver: MutationObserver | undefined;
		if (typeof MutationObserver !== "undefined") {
			mutationObserver = new MutationObserver(() => {
				syncContent();
				measure();
			});
			mutationObserver.observe(node, { childList: true, subtree: true });
		}
		return () => {
			window.removeEventListener("resize", measure);
			resizeObserver?.disconnect();
			mutationObserver?.disconnect();
		};
	}, [contentRef]);
	return [containerRef, overflows] as const;
}
