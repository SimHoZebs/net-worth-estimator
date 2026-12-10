import { act, render, screen, waitFor } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useScrollOverflow } from "./useScrollOverflow.ts";

class FakeResizeObserver {
	static instances: Array<FakeResizeObserver> = [];
	readonly observed = new Set<Element>();
	disconnected = false;
	readonly callback: ResizeObserverCallback;

	constructor(callback: ResizeObserverCallback) {
		this.callback = callback;
		FakeResizeObserver.instances.push(this);
	}

	observe(element: Element) {
		this.observed.add(element);
	}

	unobserve(element: Element) {
		this.observed.delete(element);
	}

	disconnect() {
		this.disconnected = true;
		this.observed.clear();
	}
}

function Harness({
	showContent,
	contentKey,
}: {
	showContent: boolean;
	contentKey: string;
}) {
	const contentRef = useRef<HTMLDivElement>(null);
	const [containerRef, overflows] = useScrollOverflow(contentRef);
	return (
		<>
			<div
				ref={containerRef}
				data-testid="container"
				style={{ overflowX: "auto" }}
			>
				{showContent && (
					<div key={contentKey} ref={contentRef} data-testid="content">
						content
					</div>
				)}
			</div>
			<output data-testid="state">{overflows ? "overflows" : "fits"}</output>
		</>
	);
}

function setWidths(
	element: HTMLElement,
	scrollWidth: number,
	clientWidth: number,
) {
	Object.defineProperty(element, "scrollWidth", {
		value: scrollWidth,
		configurable: true,
	});
	Object.defineProperty(element, "clientWidth", {
		value: clientWidth,
		configurable: true,
	});
}

function state() {
	return screen.getByTestId("state").textContent;
}

function allObserved() {
	return new Set(
		FakeResizeObserver.instances.flatMap((instance) => [...instance.observed]),
	);
}

beforeEach(() => {
	FakeResizeObserver.instances = [];
	vi.stubGlobal("ResizeObserver", FakeResizeObserver);
});

afterEach(() => {
	vi.unstubAllGlobals();
	vi.restoreAllMocks();
});

describe("useScrollOverflow", () => {
	it("measures content that mounts after the first effect", async () => {
		const view = render(<Harness showContent={false} contentKey="a" />);
		const container = screen.getByTestId("container");
		setWidths(container, 1000, 300);
		expect(state()).toBe("fits");

		view.rerender(<Harness showContent contentKey="a" />);

		await waitFor(() => {
			expect(state()).toBe("overflows");
		});
		expect(allObserved().has(screen.getByTestId("content"))).toBe(true);
	});

	it("re-observes and re-measures content swapped by key without a container resize", async () => {
		const view = render(<Harness showContent contentKey="first" />);
		const container = screen.getByTestId("container");
		setWidths(container, 1000, 300);
		act(() => {
			window.dispatchEvent(new Event("resize"));
		});
		expect(state()).toBe("overflows");
		const first = screen.getByTestId("content");
		expect(allObserved().has(first)).toBe(true);

		// The swapped-in content fits; only scrollWidth changes, at the same
		// clientWidth, so no container resize happens.
		setWidths(container, 200, 300);
		view.rerender(<Harness showContent contentKey="second" />);

		await waitFor(() => {
			expect(state()).toBe("fits");
		});
		const second = screen.getByTestId("content");
		expect(second).not.toBe(first);
		expect(allObserved().has(first)).toBe(false);
		expect(allObserved().has(second)).toBe(true);
	});

	it("disconnects its observers on unmount", () => {
		const mutationDisconnect = vi.spyOn(
			MutationObserver.prototype,
			"disconnect",
		);
		const view = render(<Harness showContent contentKey="a" />);

		view.unmount();

		expect(FakeResizeObserver.instances.length).toBeGreaterThan(0);
		expect(
			FakeResizeObserver.instances.every((instance) => instance.disconnected),
		).toBe(true);
		expect(mutationDisconnect).toHaveBeenCalled();
	});
});
