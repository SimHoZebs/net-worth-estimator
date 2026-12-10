export interface DevTmpEnv {
	devTmpRoot: string;
	tmpdir: string;
	gotmpdir: string;
}

export const STALE_GO_BUILD_MS: number;

export function isTmpPath(path: string): boolean;

export function cacheHome(
	env?: Record<string, string | undefined>,
	home?: string,
): string;

export function devTmpRoot(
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

export interface OwnedTempDir {
	dir: string;
	cleanup: () => void;
}

export function sweepDeadOwnedTempDirs(
	parentDir: string,
	prefix?: string,
): string[];

export function createOwnedTempDir(
	parentDir: string,
	prefix?: string,
): OwnedTempDir;

