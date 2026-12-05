import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { OutlookProjection } from "../pages/outlook/useOutlookProjection.ts";
import { ProjectionChart } from "./ProjectionChart.tsx";

// The chart engine arrives after first paint through a deferred preload:
// requestIdleCallback when available, otherwise a short setTimeout. The
// preload must die with the component, otherwise an unmounted chart starts
// dynamic imports during a later test file or worker teardown (with
// isolate: false every file shares one jsdom environment).
function pendingProjection(): OutlookProjection {
	return {
		base: null,
		range: null,
		pending: true,
		loading: false,
		stale: false,
		baseError: null,
		retryProjection: () => {},
		status: "pending",
	};
}

afterEach(() => {
	cleanup();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe("ProjectionChart plot preload", () => {
	it("cancels the deferred preload timer on unmount", () => {
		vi.useFakeTimers();
		const view = render(
			<ProjectionChart
				accounts={[]}
				outlookProjection={pendingProjection()}
				onEvidence={() => {}}
			/>,
		);
		// The preload is scheduled while mounted; unmounting clears it so no
		// chart import starts after this tree is gone.
		expect(vi.getTimerCount()).toBe(1);
		view.unmount();
		expect(vi.getTimerCount()).toBe(0);
	});

	it("cancels the idle-callback preload on unmount", () => {
		const pending = new Map<number, IdleRequestCallback>();
		let nextHandle = 1;
		vi.stubGlobal("requestIdleCallback", (callback: IdleRequestCallback) => {
			const handle = nextHandle++;
			pending.set(handle, callback);
			return handle;
		});
		const cancelIdleCallback = vi.fn((handle: number) => {
			pending.delete(handle);
		});
		vi.stubGlobal("cancelIdleCallback", cancelIdleCallback);
		// No fake timers here: installing them after stubbing would replace
		// the stubbed requestIdleCallback with sinon's, and the stubbed idle
		// path needs no timers.
		const view = render(
			<ProjectionChart
				accounts={[]}
				outlookProjection={pendingProjection()}
				onEvidence={() => {}}
			/>,
		);
		expect(pending.size).toBe(1);
		const [handle] = [...pending.keys()];
		view.unmount();
		expect(cancelIdleCallback).toHaveBeenCalledWith(handle);
		expect(pending.size).toBe(0);
	});
});
