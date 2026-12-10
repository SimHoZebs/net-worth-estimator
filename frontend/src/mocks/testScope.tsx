import { QueryClientProvider } from "@tanstack/react-query";
import { waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { expect, vi } from "vitest";
import { suspendUserScope } from "../auth/resourceScope.ts";
import {
	resetServerQueryCache,
	serverQueryClient,
} from "../state/serverQuery.ts";
import { acceptTestResource } from "./resource.ts";

// Static matchMedia stub for viewport-dependent tests. Tests that drive
// breakpoint transitions keep their own listener-tracking stub.
export function stubMatchMedia(matches: boolean): void {
	vi.stubGlobal("matchMedia", (query: string) => ({
		matches,
		media: query,
		addEventListener: () => {},
		removeEventListener: () => {},
		addListener: () => {},
		removeListener: () => {},
		dispatchEvent: () => false,
	}));
}

// One query-client scope per test: fresh cache plus the verified test user.
// Files with extra state (sync stamps, settings clients) reset those locally.
export function setupQueryScope(): void {
	vi.unstubAllGlobals();
	resetServerQueryCache();
	acceptTestResource();
}

export function teardownQueryScope(): void {
	suspendUserScope();
	vi.unstubAllGlobals();
}

// Shared QueryClientProvider wrapper for hook and page tests.
export function ServerQueryWrapper({ children }: { children: ReactNode }) {
	return createElement(
		QueryClientProvider,
		{ client: serverQueryClient() },
		children,
	);
}

// Deferred promise for gating one fetch leg behind another.
export function deferred<T>() {
	let resolve!: (value: T) => void;
	let reject!: (cause: unknown) => void;
	const promise = new Promise<T>((res, rej) => {
		resolve = res;
		reject = rej;
	});
	return { promise, resolve, reject };
}

/**
 * Wait until the outer dialog stops being marked inert by a nested popup.
 * Base UI unmounts the nested alert's portal and restores the outer
 * dialog's inert/aria-hidden marking in separate passive-effect flushes;
 * under load a click on the still-marked outer dialog can land before
 * the restore runs and never reach its handler, even though the alert
 * role and portal are already gone. Callers click only once the dialog
 * content is unmarked interactive again.
 */
export async function waitForDialogInteractive(timeout = 10000): Promise<void> {
	await waitFor(
		() => {
			const content = document.querySelector('[data-slot="dialog-content"]');
			expect(content).not.toBeNull();
			expect(content!.hasAttribute("inert")).toBe(false);
			expect(content!.hasAttribute("data-base-ui-inert")).toBe(false);
			expect(content!.getAttribute("aria-hidden")).not.toBe("true");
		},
		{ timeout },
	);
}

// Request log for fetch spies: url, method, and the scoped resource header.
export function recordedRequests(fetcher: ReturnType<typeof vi.fn>) {
	return fetcher.mock.calls.map((call) => {
		const [url, init] = call as [string, RequestInit | undefined];
		return {
			url: String(url),
			method: init?.method ?? "GET",
			resource: new Headers(init?.headers).get("Waypoint-Resource"),
		};
	});
}
