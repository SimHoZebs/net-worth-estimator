import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { OutletErrorBoundary } from "./OutletErrorBoundary.tsx";

vi.mock("@tanstack/react-router", () => ({
	Link: ({
		children,
		to,
		...props
	}: {
		children: ReactNode;
		to: string;
		[key: string]: unknown;
	}) => (
		<a href={to} {...props}>
			{children}
		</a>
	),
}));

function ThrowingPage(): ReactNode {
	throw new Error("unexpected projection shape");
}

function Workspace({
	resetKey,
	children,
}: {
	resetKey: string;
	children: ReactNode;
}) {
	return (
		<div>
			<nav aria-label="Main navigation">
				<a href="/outlook">Outlook</a>
				<a href="/transactions">Transactions</a>
			</nav>
			<OutletErrorBoundary resetKey={resetKey}>{children}</OutletErrorBoundary>
		</div>
	);
}

beforeEach(() => {
	// React logs caught render errors; the boundary handling them is the
	// behaviour under test here.
	vi.spyOn(console, "error").mockImplementation(() => {});
});

describe("OutletErrorBoundary", () => {
	it("renders the fallback with navigation present when a child throws", () => {
		render(
			<Workspace resetKey="/transactions">
				<ThrowingPage />
			</Workspace>,
		);

		expect(
			screen.getByRole("navigation", { name: "Main navigation" }),
		).toBeTruthy();
		expect(
			screen.getByRole("heading", { name: "Something went wrong" }),
		).toBeTruthy();
		const outlook = screen.getByRole("link", { name: "Go to Outlook" });
		expect(outlook.getAttribute("href")).toBe("/outlook");
		expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
	});

	it("clears the fallback when navigation moves to another page", () => {
		const view = render(
			<Workspace resetKey="/transactions">
				<ThrowingPage />
			</Workspace>,
		);
		expect(
			screen.getByRole("heading", { name: "Something went wrong" }),
		).toBeTruthy();

		view.rerender(
			<Workspace resetKey="/outlook">
				<p>Outlook page</p>
			</Workspace>,
		);

		expect(screen.getByText("Outlook page")).toBeTruthy();
		expect(
			screen.queryByRole("heading", { name: "Something went wrong" }),
		).toBeNull();
		expect(
			screen.getByRole("navigation", { name: "Main navigation" }),
		).toBeTruthy();
	});

	it("retries the same page when Try again is chosen", async () => {
		const user = userEvent.setup();
		const view = render(
			<Workspace resetKey="/transactions">
				<ThrowingPage />
			</Workspace>,
		);
		view.rerender(
			<Workspace resetKey="/transactions">
				<p>Recovered transactions</p>
			</Workspace>,
		);
		expect(
			screen.getByRole("heading", { name: "Something went wrong" }),
		).toBeTruthy();

		await user.click(screen.getByRole("button", { name: "Try again" }));

		expect(await screen.findByText("Recovered transactions")).toBeTruthy();
	});
});
