import {
	ApiError,
	ApiNetworkError,
	ApiParseError,
	parseErrorResponse,
} from "@/api/http.ts";
import { getApiBaseUrl } from "@/api/runtime.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import {
	UserScopeError,
	scopedRequest,
	scopedResponseError,
	responseScopeError,
} from "@/api/scopedRequest.ts";

export interface WaypointRequestOptions extends RequestInit {
	baseUrl?: string;
}

/** Identity requests precede user verification and do not assert a user. */
export async function waypointAuthFetch<T>(
	url: string,
	options?: WaypointRequestOptions,
): Promise<T> {
	const response = await identityRequest(url, options);
	if (!response.ok) throw await parseErrorResponse(response);
	return {
		data: await response.json(),
		status: response.status,
		headers: response.headers,
	} as T;
}

async function identityRequest(
	url: string,
	options: WaypointRequestOptions = {},
): Promise<Response> {
	const { baseUrl = getApiBaseUrl(), ...init } = options;
	return globalThis
		.fetch(`${baseUrl.replace(/\/+$/, "")}${url}`, {
			...init,
			credentials: "same-origin",
			redirect: "error",
			cache: "no-store",
		})
		.catch((cause: unknown) => {
			throw new ApiNetworkError(cause);
		});
}

/** Logout must retire local state before the redirect body is consumed. */
export async function waypointLogoutFetch<_T>(
	url: string,
	options?: WaypointRequestOptions,
): Promise<Response> {
	return identityRequest(url, options);
}

/** Preserve the response stream, including its user-scoped lifetime. */
export async function waypointStreamFetch<_T>(
	url: string,
	options?: RequestInit,
): Promise<Response> {
	return userRequest(url, options);
}

/** Binary responses use the same user assertion and guarded body lifetime. */
export async function waypointBlobFetch<T>(
	url: string,
	options?: RequestInit,
): Promise<T> {
	const response = await userRequest(url, options);
	const data = await response.blob().catch((cause: unknown) => {
		if (cause instanceof UserScopeError) throw cause;
		throw new ApiNetworkError(cause);
	});
	return { data, status: response.status, headers: response.headers } as T;
}

/**
 * Orval mutator. Generated endpoints delegate transport here so scope
 * capture, the Waypoint-Resource assertion, abort-on-scope-change, and the
 * shared error taxonomy stay in one place instead of forking a second
 * client. Application requests flow query/mutation -> generated endpoint ->
 * mutator; only the mutator uses the network transport
 * (oxlint no-restricted-globals). Resolves the full response envelope; throws UserScopeError or
 * ApiError; never resolves to Error.
 */
export async function waypointFetch<T>(
	url: string,
	options?: RequestInit,
): Promise<T> {
	const response = await userRequest(url, options);
	const headers = response.headers;
	const status = response.status;
	if (status === 204) return { data: undefined, status, headers } as T;
	const text = await response.text().catch((cause: unknown) => {
		if (cause instanceof UserScopeError) throw cause;
		throw new ApiNetworkError(cause);
	});
	if (!text.trim()) return { data: undefined, status, headers } as T;
	try {
		return { data: JSON.parse(text), status, headers } as T;
	} catch (cause) {
		throw new ApiParseError(cause);
	}
}

/**
 * Generated-client (Orval fetch) mutator. Generated URL builders encode
 * path arguments (urlEncodeParameters) but still serialize null query
 * values as the literal "null", so the URL is sanitized here at the
 * single transport boundary: null-valued query params are dropped. The
 * per-segment decode-then-encode pass is idempotent over already-encoded
 * segments (encode(decode(x)) == x for encodeURIComponent output), so it
 * is kept as a harmless normalizer rather than removed.
 * Routing mirrors the old hand client's route flags: identity routes use
 * the auth mutator and the receipt image and versioned business-logo
 * downloads use the blob mutator; all resolve the same {data, status,
 * headers} envelope the generated functions return. The unversioned
 * business-logo route is img-only: it answers 302 to the versioned asset,
 * which fetch (redirect: "error" in the scoped transport) cannot follow
 * through this dispatcher, so <img> consumers keep using it directly.
 * Logout and the stochastic SSE operation instead resolve the raw
 * Response their generated wrappers (or the SSE reader in sse.ts)
 * consume. Mutators throw the shared error taxonomy, so generated code
 * never maps errors itself.
 */
export async function waypointGeneratedFetch<T>(
	url: string,
	options?: WaypointRequestOptions,
): Promise<T> {
	const clean = sanitizeGeneratedUrl(url);
	const path = clean.split("?")[0] ?? clean;
	const method = (options?.method ?? "GET").toUpperCase();
	if (path === "/v1/auth/logout") {
		return waypointLogoutFetch(clean, options) as Promise<T>;
	}
	if (path === "/v1/projections/stochastic" && method === "POST") {
		return waypointStreamFetch(clean, options) as Promise<T>;
	}
	if (path.startsWith("/v1/auth/")) {
		return waypointAuthFetch<T>(clean, options);
	}
	if (
		method === "GET" &&
		(/^\/v1\/receipts\/[^/]+\/image$/.test(path) ||
			/^\/v1\/assets\/business-logos\/[^/]+\/[^/]+$/.test(path))
	) {
		return waypointBlobFetch<T>(clean, options);
	}
	return waypointFetch<T>(clean, options);
}

function sanitizeGeneratedUrl(url: string): string {
	const parsed = new URL(url, "http://waypoint.invalid");
	const path = parsed.pathname
		.split("/")
		.map((segment) => {
			if (segment === "") return segment;
			try {
				return encodeURIComponent(decodeURIComponent(segment));
			} catch {
				return encodeURIComponent(segment);
			}
		})
		.join("/");
	const params = new URLSearchParams();
	for (const [key, value] of parsed.searchParams) {
		if (value !== "null") params.append(key, value);
	}
	const query = params.toString();
	return query ? `${path}?${query}` : path;
}

async function userRequest(
	url: string,
	options?: RequestInit,
): Promise<Response> {
	const scope = getUserScope();
	const baseUrl = getApiBaseUrl();
	const outcome = await scopedRequest(
		baseUrl,
		`${baseUrl.replace(/\/+$/, "")}${url.startsWith("/") ? url : `/${url}`}`,
		{
			...options,
			credentials: "same-origin",
			redirect: "error",
			cache: "no-store",
		},
		globalThis.fetch.bind(globalThis),
		scope,
	).catch((cause: unknown) => {
		if (cause instanceof ApiError) throw cause;
		throw new ApiNetworkError(cause);
	});
	if (outcome instanceof Error) throw outcome;
	const { response, scope: verified } = outcome;
	if (!response.ok) {
		const failure = await parseErrorResponse(response);
		throw scopedResponseError(verified, failure);
	}
	const stale = responseScopeError(verified);
	if (stale) throw stale;
	return response;
}
