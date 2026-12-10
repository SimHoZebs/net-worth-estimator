import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiNetworkError } from "../api/http.ts";
import { setupToastSpy, type ToastRecord } from "../mocks/toastSpy.ts";
import type { SafeSpendingSettings } from "../api/contracts.ts";
import {
	acceptUserScope,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "../auth/resourceScope.ts";
import { THEME_STORAGE_KEY, clearThemeMemory } from "./persisted.ts";
import {
	getThemePreference,
	rehydrateThemeFromStorage,
	setThemePreference,
} from "./useTheme.ts";
import {
	resetSafeSpendingSettings,
	sanitizeSafeSpendingSettings,
	defaultSafeSpendingSettings,
	refreshSafeSpendingSettings,
	safeSpendingSettingsKey,
} from "./useSafeSpendingSettings.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { safeSpendingSettingsObserver as useSafeSpendingSettings } from "../mocks/safeSpendingSettings.ts";
import { memoryStorage, stubStorage } from "../mocks/storage.ts";
import { GUEST_USER_ID, GUEST_USER_SUBJECT } from "../mocks/resource.ts";

const A = `users/${"a".repeat(64)}`;
const B = `users/${"b".repeat(64)}`;

function acceptOwner(id: string = A, apiBaseUrl = canonicalApiBaseUrl("")) {
	const scope = acceptUserScope(
		{
			apiBaseUrl,
			resource: {
				id,
				permissions: ["user:read", "user:write"],
			},
			subject: id === GUEST_USER_ID ? GUEST_USER_SUBJECT : id,
		},
		suspendUserScope(),
	);
	if (!scope) throw new Error("The fixture scope could not be verified.");
	return scope;
}

async function verifyOwner(
	id: string = A,
	apiBaseUrl = canonicalApiBaseUrl(""),
) {
	const scope = acceptOwner(id, apiBaseUrl);
	await refreshSafeSpendingSettings();
	expect(
		serverQueryClient().getQueryState(safeSpendingSettingsKey(scope))?.status,
	).toBe("success");
	return scope;
}

function ok(body: unknown, resource: string | null = A) {
	const headers = new Headers({ "content-type": "application/json" });
	if (resource) headers.set("Waypoint-Resource", resource);
	return new Response(JSON.stringify(body), { headers });
}

function err(status: number, resource: string | null = A) {
	return new Response(JSON.stringify({ title: "Server error" }), {
		status,
		headers: {
			"content-type": "application/json",
			...(resource ? { "Waypoint-Resource": resource } : {}),
		},
	});
}

const server = {
	backend: new Map<string, SafeSpendingSettings>(),
	putStatus: 0,
	putErrors: [] as Error[],
	getError: null as Error | null,
	puts: [] as unknown[],
};

let published: ToastRecord[] = [];
let closed: (string | undefined)[] = [];

function backendKey() {
	return `${getUserScope().apiBaseUrl}:${getUserScope().resource?.id}`;
}

function stubSettingsFetch() {
	const resource = () => getUserScope().resource?.id ?? null;
	return vi.fn(async (url: unknown, init?: RequestInit) => {
		if (!String(url).endsWith("/v1/safe-spending-settings"))
			return ok({}, resource());
		if ((init?.method ?? "GET") !== "GET") {
			server.puts.push(JSON.parse(String(init?.body ?? "{}")));
			const failure = server.putErrors.shift();
			if (failure) throw failure;
			if (server.putStatus) return err(server.putStatus, resource());
			const body = JSON.parse(String(init?.body ?? "{}"));
			server.backend.set(backendKey(), body);
			return ok({ settings: body }, resource());
		}
		if (server.getError) throw server.getError;
		return ok(
			{ settings: server.backend.get(backendKey()) ?? null },
			resource(),
		);
	});
}

beforeEach(async () => {
	const spy = setupToastSpy();
	published = spy.published;
	closed = spy.closed;
	vi.unstubAllGlobals();
	suspendUserScope();
	stubStorage(memoryStorage());
	clearThemeMemory();
	setThemePreference("system");
	resetSafeSpendingSettings();
	server.backend.clear();
	server.putStatus = 0;
	server.putErrors = [];
	server.getError = null;
	server.puts = [];
	vi.stubGlobal("fetch", stubSettingsFetch());
	try {
		window.localStorage.clear();
	} catch {
		// Ignore.
	}
	await verifyOwner();
});

afterEach(() => {
	suspendUserScope();
	clearThemeMemory();
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

describe("unified persisted prefs", () => {
	it("reports a failed save and retries the latest settings", async () => {
		server.putErrors.push(new Error("Offline"));
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 123 });
		await vi.waitFor(() =>
			expect(published).toContainEqual(
				expect.objectContaining({
					id: "safe-spending-settings",
					type: "error",
					description: expect.stringContaining("not saved"),
				}),
			),
		);
		const options = published.find(
			(entry) => entry.id === "safe-spending-settings",
		);
		expect(options?.actionProps?.children).toBe("Retry save");
		(options?.actionProps?.onClick as (() => void) | undefined)?.();
		await vi.waitFor(() => expect(closed).toContain("safe-spending-settings"));
		expect(
			(server.puts.at(-1) as { savingsTarget?: number }).savingsTarget,
		).toBe(123);
	});

	it("omits the global retry action when the caller owns its retry path", async () => {
		server.putErrors.push(new Error("Offline"));
		await expect(
			useSafeSpendingSettings
				.getState()
				.updateSettings({ savingsTarget: 123 }, { retry: false }),
		).rejects.toBeInstanceOf(ApiNetworkError);
		await vi.waitFor(() =>
			expect(published).toContainEqual(
				expect.objectContaining({
					id: "safe-spending-settings",
					type: "error",
					description: expect.stringContaining("not saved"),
				}),
			),
		);
		const options = published.find(
			(entry) => entry.id === "safe-spending-settings",
		);
		expect(options?.actionProps).toBeUndefined();
	});

	it("restores a successful pre-write snapshot when both the save and recovery read fail", async () => {
		server.putErrors.push(new Error("Offline"));
		server.getError = new Error("Recovery offline");
		await expect(
			useSafeSpendingSettings
				.getState()
				.updateSettings({ savingsTarget: 500 }, { retry: false }),
		).rejects.toBeInstanceOf(ApiNetworkError);

		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(0);
		expect(
			serverQueryClient().getQueryState(safeSpendingSettingsKey())?.status,
		).toBe("success");
	});

	it("restores the saved goal before pairing it with a summary after a failed write", async () => {
		await useSafeSpendingSettings
			.getState()
			.updateSettings({ savingsTarget: 100 });
		server.putErrors.push(new Error("Offline"));
		const pending = useSafeSpendingSettings
			.getState()
			.updateSettings({ savingsTarget: 500 });
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(500);
		await expect(pending).rejects.toBeInstanceOf(ApiNetworkError);
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(100);
	});
	it("does not mount financial preferences when the backend read fails", async () => {
		const transport = new Error("Settings unavailable");
		server.getError = transport;
		acceptOwner(B);
		const failure = await refreshSafeSpendingSettings().catch(
			(cause: unknown) => cause,
		);
		expect(failure).toBeInstanceOf(ApiNetworkError);
		expect((failure as Error).cause).toBe(transport);
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 999 });
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(
			defaultSafeSpendingSettings().savingsTarget,
		);
		expect(server.puts).toHaveLength(0);
	});

	it("serializes rapid edits and stores them only in the backend", async () => {
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 123 });
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 456 });
		await refreshSafeSpendingSettings();
		expect(
			server.puts.map(
				(body) => (body as { savingsTarget?: number }).savingsTarget,
			),
		).toEqual([123, 456]);
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(456);
	});
	it("reads the stored plain-string preference and keeps corrupt data safe", async () => {
		window.localStorage.setItem(THEME_STORAGE_KEY, "dark");
		rehydrateThemeFromStorage();
		expect(getThemePreference()).toBe("dark");

		window.localStorage.setItem(THEME_STORAGE_KEY, "light");
		rehydrateThemeFromStorage();
		expect(getThemePreference()).toBe("light");

		setThemePreference("system");
		window.localStorage.setItem(THEME_STORAGE_KEY, "{bad");
		rehydrateThemeFromStorage();
		expect(getThemePreference()).toBe("system");
	});

	it("persists explicit income sources and an empty selection across reloads", async () => {
		useSafeSpendingSettings
			.getState()
			.updateSettings({ incomeScheduleIds: ["salary", "partner"] });
		await refreshSafeSpendingSettings();
		expect(useSafeSpendingSettings.getState().incomeScheduleIds).toEqual([
			"salary",
			"partner",
		]);
		useSafeSpendingSettings
			.getState()
			.updateSettings({ incomeScheduleIds: [] });
		await refreshSafeSpendingSettings();
		expect(useSafeSpendingSettings.getState().incomeScheduleIds).toEqual([]);
	});

	it("sanitizes income rule IDs with automatic null", () => {
		expect(
			sanitizeSafeSpendingSettings({
				incomeScheduleIds: ["salary", 123, "", "salary", "partner"],
			}).incomeScheduleIds,
		).toEqual(["salary", "partner"]);
		// null or missing is automatic; an explicit empty list means none.
		for (const incomeScheduleIds of [null, undefined, "salary"]) {
			expect(
				sanitizeSafeSpendingSettings({ incomeScheduleIds }).incomeScheduleIds,
			).toEqual(null);
		}
		expect(
			sanitizeSafeSpendingSettings({ incomeScheduleIds: [] }).incomeScheduleIds,
		).toEqual([]);
		expect(
			sanitizeSafeSpendingSettings({ incomeScheduleIds: [123] })
				.incomeScheduleIds,
		).toEqual([]);
	});

	it("sanitizes safe spending settings with clamping and drops unknown fields", () => {
		expect(
			sanitizeSafeSpendingSettings({ savingsTarget: -5 }).savingsTarget,
		).toBe(0);
		expect(
			sanitizeSafeSpendingSettings({ savingsTarget: 50 }).savingsTarget,
		).toBe(50);
		expect(
			sanitizeSafeSpendingSettings(null).savingsTarget,
		).toBeGreaterThanOrEqual(0);
		const state = sanitizeSafeSpendingSettings({
			savingsTarget: 100,
			mandatoryFrame: "cycle",
		});
		expect(state.savingsTarget).toBe(100);
		expect(state).not.toHaveProperty("mandatoryFrame");
	});
});

describe("financial preference owner isolation", () => {
	it("keeps every financial amount, date, and selected resource ID isolated across users and sample data", async () => {
		const settingsA = {
			savingsTarget: 12345,
			cardAccountIds: ["private-a-card"],
			cashAccountIds: ["private-a-cash"],
			incomeScheduleIds: ["private-a-income", "private-a-partner"],
			billScheduleIds: ["private-a-bill"],
		};
		useSafeSpendingSettings.getState().updateSettings(settingsA);
		await refreshSafeSpendingSettings();
		await verifyOwner(B);
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		const settingsB = {
			savingsTarget: 678,
			cardAccountIds: ["private-b-card"],
			cashAccountIds: ["private-b-cash"],
			incomeScheduleIds: [],
			billScheduleIds: ["private-b-bill"],
		};
		useSafeSpendingSettings.getState().updateSettings(settingsB);
		await refreshSafeSpendingSettings();
		await verifyOwner(GUEST_USER_ID);
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		useSafeSpendingSettings.getState().updateSettings({
			savingsTarget: 42,
			incomeScheduleIds: ["sample-income"],
		});
		await refreshSafeSpendingSettings();
		await verifyOwner(A);
		expect(useSafeSpendingSettings.getState()).toMatchObject(settingsA);
		await verifyOwner(B);
		expect(useSafeSpendingSettings.getState()).toMatchObject(settingsB);
		await verifyOwner(GUEST_USER_ID);
		expect(useSafeSpendingSettings.getState()).toMatchObject({
			savingsTarget: 42,
			incomeScheduleIds: ["sample-income"],
		});
	});

	it("resets synchronously during verification and rejects stale actions without overwriting saved preferences", async () => {
		const oldAction = useSafeSpendingSettings.getState().updateSettings;
		oldAction({ savingsTarget: 123, incomeScheduleIds: ["private-a-income"] });
		await refreshSafeSpendingSettings();
		suspendUserScope();
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		oldAction({ savingsTarget: 999, cardAccountIds: ["stale-a-card"] });
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 555 });
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		await verifyOwner(B);
		oldAction({ savingsTarget: 999, incomeScheduleIds: ["stale-a-income"] });
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		await verifyOwner(A);
		expect(useSafeSpendingSettings.getState()).toMatchObject({
			savingsTarget: 123,
			incomeScheduleIds: ["private-a-income"],
		});
	});

	it("isolates the sample and API origins without changing global display preferences", async () => {
		setThemePreference("dark");
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 100 });
		await refreshSafeSpendingSettings();
		acceptOwner(A, "https://different-api.example");
		// A foreign API origin cannot reach the network: the scope boundary
		// blocks the request instead of sending workspace credentials there.
		await expect(refreshSafeSpendingSettings()).rejects.toThrow(
			/The API address does not match/,
		);
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(
			defaultSafeSpendingSettings().savingsTarget,
		);
		await verifyOwner(GUEST_USER_ID);
		useSafeSpendingSettings.getState().updateSettings({
			savingsTarget: 200,
			incomeScheduleIds: ["sample-income"],
		});
		await refreshSafeSpendingSettings();
		await verifyOwner(A);
		expect(useSafeSpendingSettings.getState().savingsTarget).toBe(100);
		await verifyOwner(GUEST_USER_ID);
		expect(useSafeSpendingSettings.getState()).toMatchObject({
			savingsTarget: 200,
			incomeScheduleIds: ["sample-income"],
		});
		suspendUserScope();
		expect(getThemePreference()).toBe("dark");
		expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
	});

	it("uses the backend when browser storage is blocked", async () => {
		stubStorage({
			...memoryStorage(),
			getItem: () => {
				throw new Error("Blocked");
			},
			setItem: () => {
				throw new Error("Blocked");
			},
		});
		await verifyOwner(A);
		useSafeSpendingSettings.getState().updateSettings({
			savingsTarget: 111,
			billScheduleIds: ["private-a-bill"],
		});
		await refreshSafeSpendingSettings();
		await verifyOwner(B);
		expect(useSafeSpendingSettings.getState()).toMatchObject(
			defaultSafeSpendingSettings(),
		);
		useSafeSpendingSettings.getState().updateSettings({ savingsTarget: 222 });
		await verifyOwner(A);
		expect(useSafeSpendingSettings.getState()).toMatchObject({
			savingsTarget: 111,
			billScheduleIds: ["private-a-bill"],
		});
	});
});
