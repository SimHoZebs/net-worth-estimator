export interface DevTmpEnv {
	devTmpRoot: string;
	tmpdir: string;
	gotmpdir: string;
}

export const STALE_GO_BUILD_MS: number;
export const CACHE_PRUNE_MAX_AGE_MS: number;
export const CACHE_PRUNE_KEEP_NEWEST: number;
export const CACHE_PRUNE_RECENT_MS: number;
export const CACHE_LOCK_STALE_MS: number;
export const CACHE_LAST_USED_NAME: string;

export function isTmpPath(path: string): boolean;

export function cacheHome(
	env?: Record<string, string | undefined>,
	home?: string,
): string;

export function devCacheRoot(
	env?: Record<string, string | undefined>,
	home?: string,
): string;

export function devTmpRoot(
	env?: Record<string, string | undefined>,
	home?: string,
): string;

export function migrationToolsRoot(
	env?: Record<string, string | undefined>,
	home?: string,
): string;

export function resolveDevTmp(
	env?: Record<string, string | undefined>,
	home?: string,
	cwd?: string,
): DevTmpEnv;

export function ensureDevTmp(
	env?: Record<string, string | undefined>,
	home?: string,
	options?: { cwd?: string; now?: number; staleGoBuildMs?: number },
): DevTmpEnv;

export function touchLastUsed(
	entryPath: string,
	markerName?: string,
): Promise<void>;

export function pruneCacheEntries(
	root: string,
	options?: {
		currentKey?: string | null;
		now?: number;
		maxAgeMs?: number;
		keepNewest?: number;
		recentMs?: number;
		lockStaleMs?: number;
		lockName?: string;
		markerName?: string;
		onClaimed?: ((entryPath: string) => void | Promise<void>) | null;
	},
): Promise<string[]>;
