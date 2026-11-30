export const THEME_STORAGE_KEY = "waypoint-theme";

let memory: string | null = null;

function browserStorage(): Storage | null {
	try {
		if (typeof window === "undefined") return null;
		return window.localStorage ?? null;
	} catch {
		return null;
	}
}

/** Read the theme preference, falling back to memory when storage is blocked. */
export function readThemeStorage(): string | null {
	const storage = browserStorage();
	if (storage) {
		try {
			return storage.getItem(THEME_STORAGE_KEY);
		} catch {
			// Fall through to memory.
		}
	}
	return memory;
}

/** Persist the theme preference, keeping a memory copy when storage is blocked. */
export function writeThemeStorage(value: string): void {
	const storage = browserStorage();
	if (storage) {
		try {
			storage.setItem(THEME_STORAGE_KEY, value);
			return;
		} catch {
			// Storage full or blocked: keep the memory copy only.
		}
	}
	memory = value;
}

/** Test hook: clears the memory fallback between cases. */
export function clearThemeMemory(): void {
	memory = null;
}
