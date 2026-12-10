import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type {
	FinancialProfile,
	FinancialProfileView,
} from "@/api/contracts.ts";
import { setupToastSpy } from "@/mocks/toastSpy.ts";
import { WorkspaceLayout } from "@/workspace/WorkspaceLayout.tsx";
import { useFinancialProfileOnboarding } from "./FinancialProfileOnboarding.tsx";
import { SessionContext, type Session } from "./sessionContext.ts";

const notificationCenterMounts = vi.hoisted(() => ({ count: 0 }));

let toastSpy: ReturnType<typeof setupToastSpy>;

const state = vi.hoisted(() => ({
	view: null as FinancialProfileView | null,
	isSuccess: false,
	isError: false,
	isPending: false,
	readOnly: false,
	saveProfile: vi.fn(
		async (_profile: FinancialProfile): Promise<FinancialProfileView> => {
			throw new Error("saveProfile fixture not configured");
		},
	),
	scopeKey: "scope-a",
}));

vi.mock("@/state/useFinancialProfile.ts", () => ({
	useFinancialProfile: () => ({
		query: {
			data: state.view ?? undefined,
			isSuccess: state.isSuccess,
			isError: state.isError,
			isPending: state.isPending,
		},
		profile: state.view?.profile ?? null,
		likelyIncome: state.view?.likelyIncome ?? null,
		likelyIncomeUnavailable: state.view?.likelyIncomeUnavailable,
		isEnabled: true,
		scopeKey: state.scopeKey,
		saving: false,
		saveProfile: state.saveProfile,
	}),
	useCitySearch: () => ({
		cities: [],
		isFetching: false,
		isError: false,
		query: { isSuccess: false },
	}),
}));

vi.mock("@/state/useUserScope.ts", () => ({
	useUserReadOnly: () => state.readOnly,
}));
vi.mock("@/pages/sources/SyncOnboarding.tsx", () => ({
	SyncOnboarding: ({ onConnected }: { onConnected: () => void }) => (
		<div>
			<p>Sync onboarding fixture</p>
			<button type="button" onClick={onConnected}>
				Fixture connected
			</button>
		</div>
	),
}));

vi.mock("@/components/NotificationCenter.tsx", async () => {
	const React = await import("react");
	return {
		NotificationCenter: () => {
			React.useEffect(() => {
				notificationCenterMounts.count += 1;
			}, []);
			return null;
		},
	};
});

function sessionFixture(authenticated = true): Session {
	return {
		enabled: true,
		authenticated,
		allowed: true,
		resource: { id: "users/a", permissions: ["user:read", "user:write"] },
		user: { subject: "users/a", name: "Account A" },
	};
}

function viewFixture(
	profile?: Partial<FinancialProfile>,
): FinancialProfileView {
	return {
		profile: {
			city: null,
			monthlySavingsGoal: 0,
			statedAnnualIncome: null,
			onboardedAt: null,
			...profile,
		},
		likelyIncome: null,
		likelyIncomeUnavailable: "no-evidence",
	};
}

function OnboardingWorkspace() {
	const onboarding = useFinancialProfileOnboarding();
	return (
		<WorkspaceLayout
			navigation={<nav aria-label="App navigation">App navigation</nav>}
			header={<div>App header</div>}
			takeover={onboarding.status === "app" ? undefined : onboarding.element}
		>
			<div data-testid="app-content">App content</div>
		</WorkspaceLayout>
	);
}

function onboardingTree(session: Session) {
	return (
		<SessionContext
			value={{
				session,
				phase: "ready",
				error: "",
				refresh: vi.fn(async () => {}),
				retry: vi.fn(async () => {}),
				logout: vi.fn(async () => {}),
				logoutPending: false,
				retryPending: false,
			}}
		>
			<OnboardingWorkspace />
		</SessionContext>
	);
}

function renderOnboarding(session: Session = sessionFixture()) {
	return render(onboardingTree(session));
}

function savedView(profile: FinancialProfile): FinancialProfileView {
	return {
		profile,
		likelyIncome: null,
		likelyIncomeUnavailable: "no-evidence",
	};
}

function step1Heading(): HTMLElement {
	return screen.getByRole("heading", { name: "About you" });
}
function step2Heading(): HTMLElement {
	return screen.getByRole("heading", { name: "Connect a bank" });
}

function expectAppShell() {
	expect(
		screen.getByRole("navigation", { name: "App navigation" }),
	).toBeTruthy();
	expect(screen.getByTestId("app-content")).toBeTruthy();
}

function expectPendingFallback(container: HTMLElement) {
	expectOnboardingShellAbsent();
	const frame = container.querySelector(
		'[data-slot="workspace-takeover"] > main',
	);
	expect(frame).toBeTruthy();
	expect(frame?.className).toContain("bg-background");
	expect(frame?.getAttribute("aria-hidden")).toBe("true");
	expect(frame?.textContent).toBe("");
	expect(screen.queryByRole("heading", { name: "About you" })).toBeNull();
}

function expectOnboardingShellAbsent() {
	expect(
		screen.queryByRole("navigation", { name: "App navigation" }),
	).toBeNull();
	expect(screen.queryByText("App header")).toBeNull();
	expect(screen.queryByTestId("app-content")).toBeNull();
	expect(document.querySelector('[data-slot="sidebar-inset"]')).toBeNull();
	expect(screen.queryByRole("dialog")).toBeNull();
}

beforeEach(() => {
	toastSpy = setupToastSpy();
	notificationCenterMounts.count = 0;
	state.view = viewFixture();
	state.isSuccess = true;
	state.isError = false;
	state.isPending = false;
	state.readOnly = false;
	state.scopeKey = "scope-a";
	state.saveProfile.mockReset();
	state.saveProfile.mockImplementation(async (profile: FinancialProfile) =>
		savedView(profile),
	);
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
});

describe("FinancialProfileOnboarding", () => {
	it("renders full-screen step 1 instead of the app shell for a new profile", async () => {
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		expectOnboardingShellAbsent();
		expect(screen.getByRole("main")).toBeTruthy();
		expect(screen.getByText("Step 1 of 2")).toBeTruthy();
		expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
		expect(
			screen.getByRole("button", { name: "Save & continue" }),
		).toBeTruthy();
		expect(screen.getByRole("button", { name: "Skip" })).toBeTruthy();
		expect(document.activeElement).toBe(step1Heading());
	});

	it("Save & continue stamps onboarding and advances to focused step 2", async () => {
		const user = userEvent.setup();
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		const monthly = screen.getByLabelText("Monthly savings goal ($)");
		await user.clear(monthly);
		await user.type(monthly, "750");
		await user.click(screen.getByRole("button", { name: "Save & continue" }));
		expect(state.saveProfile).toHaveBeenCalledTimes(1);
		const saved = state.saveProfile.mock.calls[0]![0];
		expect(saved.monthlySavingsGoal).toBe(750);
		expect(typeof saved.onboardedAt).toBe("string");
		expect(Number.isNaN(Date.parse(saved.onboardedAt!))).toBe(false);
		expectOnboardingShellAbsent();
		expect(screen.getByText("Step 2 of 2")).toBeTruthy();
		expect(screen.getByText("Sync onboarding fixture")).toBeTruthy();
		expect(screen.getByRole("button", { name: "Skip for now" })).toBeTruthy();
		expect(screen.getByRole("button", { name: "Done" })).toBeTruthy();
		expect(document.activeElement).toBe(step2Heading());
	});

	it("Skip stamps the stored profile and Skip for now exits to the app", async () => {
		const user = userEvent.setup();
		state.view = viewFixture({
			monthlySavingsGoal: 300,
			statedAnnualIncome: 50000,
		});
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.type(screen.getByLabelText("Stated annual income ($)"), "99999");
		await user.click(screen.getByRole("button", { name: "Skip" }));
		expect(state.saveProfile).toHaveBeenCalledTimes(1);
		const saved = state.saveProfile.mock.calls[0]![0];
		expect(saved.monthlySavingsGoal).toBe(300);
		expect(saved.statedAnnualIncome).toBe(50000);
		expect(typeof saved.onboardedAt).toBe("string");
		await user.click(screen.getByRole("button", { name: "Skip for now" }));
		expectAppShell();
	});

	it("step 2 Done leaves onboarding and shows the app", async () => {
		expect.hasAssertions();
		const user = userEvent.setup();
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.click(screen.getByRole("button", { name: "Skip" }));
		await user.click(screen.getByRole("button", { name: "Done" }));
		expectAppShell();
	});

	it("makes Done primary once connected; Skip is the obvious way out before then", async () => {
		const user = userEvent.setup();
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.click(screen.getByRole("button", { name: "Skip" }));
		const done = screen.getByRole("button", { name: "Done" });
		const skip = screen.getByRole("button", { name: "Skip for now" });
		expect(done.className).toContain("bg-secondary");
		expect(skip.className).toContain("bg-primary");
		await user.click(screen.getByRole("button", { name: "Fixture connected" }));
		expect(done.className).toContain("bg-primary");
		expect(skip.className).toContain("bg-secondary");
	});

	it("does not open when the profile already has an onboarding stamp", () => {
		expect.hasAssertions();
		state.view = viewFixture({ onboardedAt: "2026-01-01T00:00:00.000Z" });
		renderOnboarding();
		expectAppShell();
	});

	it("holds the neutral fallback without the shell while the profile query is pending", () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		const first = renderOnboarding();
		expectPendingFallback(first.container);
	});

	it("resolves from pending directly to onboarding without rendering the nav in between", async () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		const first = renderOnboarding();
		expectPendingFallback(first.container);

		let navSeen = false;
		const observer = new MutationObserver((records) => {
			for (const record of records) {
				for (const node of record.addedNodes) {
					if (
						node instanceof Element &&
						(node.matches('nav[aria-label="App navigation"]') ||
							node.querySelector('nav[aria-label="App navigation"]'))
					)
						navSeen = true;
				}
			}
		});
		observer.observe(document.body, { childList: true, subtree: true });
		try {
			state.view = viewFixture();
			state.isSuccess = true;
			state.isPending = false;
			first.rerender(onboardingTree(sessionFixture()));
			await screen.findByRole("heading", { name: "About you" });
		} finally {
			observer.disconnect();
		}
		expect(navSeen).toBe(false);
		expectOnboardingShellAbsent();
	});

	it("resolves from pending to the app once the profile is stamped", async () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		const first = renderOnboarding();
		expectPendingFallback(first.container);
		state.view = viewFixture({ onboardedAt: "2026-01-01T00:00:00.000Z" });
		state.isSuccess = true;
		state.isPending = false;
		first.rerender(onboardingTree(sessionFixture()));
		await screen.findByTestId("app-content");
		expectAppShell();
	});

	it("shows the app, never the fallback, when the profile query errors", async () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		const first = renderOnboarding();
		expectPendingFallback(first.container);
		state.isPending = false;
		state.isError = true;
		first.rerender(onboardingTree(sessionFixture()));
		await screen.findByTestId("app-content");
		expectAppShell();
	});

	it("does not open for guests or read-only sessions, and never waits for them", () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		renderOnboarding(sessionFixture(false));
		expectAppShell();
		cleanup();
		state.readOnly = true;
		renderOnboarding();
		expectAppShell();
	});

	it("does not open when session access is not allowed, and never waits", () => {
		expect.hasAssertions();
		state.view = null;
		state.isSuccess = false;
		state.isPending = true;
		renderOnboarding({ ...sessionFixture(), allowed: false });
		expectAppShell();
	});

	it("shows a rejected Save & continue inline, keeps step 1, and retries", async () => {
		const user = userEvent.setup();
		state.saveProfile.mockRejectedValueOnce(new Error("Offline"));
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.click(screen.getByRole("button", { name: "Save & continue" }));
		expect(step1Heading()).toBeTruthy();
		expect(screen.queryByText("Sync onboarding fixture")).toBeNull();
		expect(screen.getByRole("alert").textContent).toContain("Offline");
		expect(toastSpy.published).toEqual([]);
		await user.click(screen.getByRole("button", { name: "Save & continue" }));
		expect(step2Heading()).toBeTruthy();
	});

	it("shows a rejected Skip inline, keeps step 1, and retries without unhandled rejection", async () => {
		const user = userEvent.setup();
		state.saveProfile.mockRejectedValueOnce(new Error("Skip offline"));
		renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.click(screen.getByRole("button", { name: "Skip" }));
		expect(step1Heading()).toBeTruthy();
		expect(screen.getByRole("alert").textContent).toContain("Skip offline");
		expect(toastSpy.published).toEqual([]);
		await user.click(screen.getByRole("button", { name: "Skip" }));
		expect(step2Heading()).toBeTruthy();
	});

	it("keeps shell-local infrastructure mounted across onboarding opening and closing", async () => {
		const user = userEvent.setup();
		state.view = viewFixture({ onboardedAt: "2026-01-01T00:00:00.000Z" });
		const first = renderOnboarding();
		expectAppShell();
		expect(notificationCenterMounts.count).toBe(1);

		state.view = viewFixture();
		first.rerender(onboardingTree(sessionFixture()));
		expectOnboardingShellAbsent();
		expect(notificationCenterMounts.count).toBe(1);
		await screen.findByRole("heading", { name: "About you" });

		await user.click(screen.getByRole("button", { name: "Skip" }));
		await user.click(screen.getByRole("button", { name: "Skip for now" }));
		expectAppShell();
		expect(notificationCenterMounts.count).toBe(1);
	});

	it("resets its phase when the scope changes to another user", async () => {
		const user = userEvent.setup();
		const first = renderOnboarding();
		await screen.findByRole("heading", { name: "About you" });
		await user.click(screen.getByRole("button", { name: "Skip" }));
		expect(step2Heading()).toBeTruthy();
		const sessionB: Session = {
			...sessionFixture(),
			resource: { id: "users/b", permissions: ["user:read", "user:write"] },
			user: { subject: "users/b", name: "Account B" },
		};
		state.scopeKey = "scope-b";
		state.view = viewFixture();
		first.rerender(onboardingTree(sessionB));
		expect(step1Heading()).toBeTruthy();
		expect(screen.getByText("Step 1 of 2")).toBeTruthy();
		expect(screen.queryByText("Sync onboarding fixture")).toBeNull();
	});
});
