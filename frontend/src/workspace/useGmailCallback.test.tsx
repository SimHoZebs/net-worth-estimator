import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router";
import { render, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { createWorkspaceRouter } from "./router.ts";

vi.mock("../state/useUserScope.ts", () => ({
	useUserScope: () => ({
		status: "ready",
		key: "test-scope",
		apiBaseUrl: "",
		resource: { id: "users/test", permissions: [] },
		subject: null,
	}),
	useUserReadOnly: () => false,
}));

describe("useGmailCallback under a mount", () => {
	it("removes the gmail flag without dropping the /app prefix", async () => {
		const router = createWorkspaceRouter(
			createMemoryHistory({
				initialEntries: ["/app/outlook?gmail=connected"],
			}),
			{ basepath: "/app" },
		);
		await router.load();
		expect(router.state.location.publicHref).toBe(
			"/app/outlook?gmail=connected",
		);

		render(
			<QueryClientProvider
				client={
					new QueryClient({
						defaultOptions: { queries: { retry: false } },
					})
				}
			>
				<RouterProvider router={router} />
			</QueryClientProvider>,
		);

		await waitFor(() => {
			expect(router.state.location.search.gmail).toBeUndefined();
		});
		expect(router.state.location.pathname).toBe("/outlook");
		expect(router.state.location.publicHref).toBe("/app/outlook");
		expect(router.history.location.href).toBe("/app/outlook");
	});
});
