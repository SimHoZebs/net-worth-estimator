/**
 * Hand-maintained Waypoint client. Every operation routes through the five
 * mutators in ../waypoint-fetch.ts; route/method metadata is checked against
 * frontend/openapi.snapshot.json by clientBoundary.test.ts.
 */
import type {
	AccountBalancesOutputBody,
	AccountBody,
	AccountDeleteBody,
	AccountPasswordChange,
	AccountPasswordChanged,
	AccountProfile,
	AccountProfileUpdate,
	AccountSessionRevoked,
	AccountSessions,
	AddPatternToExistingScheduleRequest,
	AddPatternToExistingScheduleResponse,
	AmountPreset,
	AmountResolversOutputBody,
	AnalysisFeedbackInput,
	AnalysisFindingsOutputBody,
	AttachReceiptBody,
	CardStatementsOutputBody,
	CheckpointListOutputBody,
	ConfirmTransferPairRequest,
	ConfirmTransferPairResponse,
	CreatePatternToNewScheduleResponse,
	DeleteAmountPresetResponse,
	DeleteReceiptResponse,
	DeterministicOutputBody,
	DismissAnalysisFindingRequest,
	DismissAnalysisFindingResponse,
	EvaluationSummaryOutputBody,
	EvaluationUpdate,
	FinancialModelResponse,
	FlowsOutputBody,
	GetReceiptImageParams,
	GmailAuthURLOutputBody,
	GmailCredentialBody,
	GmailLookbackInputBody,
	GmailOauthCallbackParams,
	GmailReceiptOutputBody,
	GmailReceiptsOutputBody,
	GmailReviewInputBody,
	ImportModelBody,
	ImportModelOutputBody,
	IntegrationListOutputBody,
	LinkListOutputBody,
	ListAccountBalancesParams,
	ListAnalysesResponse,
	ListAnalysisFindingsParams,
	ListCardStatementsParams,
	ListCheckpointsParams,
	ListGmailReceiptsParams,
	ListPlannedPurchasesResponse,
	ListReceiptsResponse,
	ListScheduleOccurrencesParams,
	ListSchedulesParams,
	ListTransactionsParams,
	ListTransferLinksResponse,
	LoanTerms,
	LogoutResponse,
	MoveAmountPresetRequest,
	MoveAmountPresetResponse,
	MoveScheduleRequest,
	PinnedEvaluationsInputBody,
	PinnedEvaluationsOutputBody,
	PlannedPurchaseBody,
	PositionOutputBody,
	PositionRequestBody,
	PresetListOutputBody,
	PresetWriteResult,
	PreviewPatternToExistingScheduleParams,
	PreviewPatternToExistingScheduleResponse,
	PreviewPatternToNewScheduleResponse,
	ProjectionRequestBody,
	ReceiptOutputBody,
	RemoveTransferLinkResponse,
	ReorderInputBody,
	ReorderOutputBody,
	ReplaceReceiptImageBody,
	ReviewAnalysisFindingResponse,
	ReviewReceiptRequest,
	RevokeAccountSessionParams,
	SafeSpendingBody,
	SafeSpendingOutputBody,
	SafeSpendingSummary,
	ScanSummary,
	ScheduleAmendBody,
	ScheduleCreateBody,
	ScheduleEndBody,
	ScheduleEndOutputBody,
	ScheduleFromTransactionBody,
	ScheduleListOutputBody,
	ScheduleOccurrencesOutputBody,
	ScheduleRescheduleBody,
	SessionResponse,
	SetStatementAllocationStateRequest,
	SettleCandidatesOutputBody,
	StatementAllocationInputBody,
	StatementAllocationOutputBody,
	StatementPaymentSuggestionsOutputBody,
	StatusOutputBody,
	StochasticRequest,
	SupersedeInputBody,
	SupersedeOutputBody,
	SyncCredentialBody,
	SyncCredentialInputBody,
	SyncOutputBody,
	TermsBody,
	TransactionAmendBody,
	TransactionCatalogOutputBody,
	TransactionCategoryBody,
	TransactionCategoryOutputBody,
	TransactionClaimBody,
	TransactionListOutputBody,
	TransactionRecordBody,
	WriteResultAccount,
	WriteResultEvaluationUpdate,
	WriteResultPaymentTerms,
	WriteResultPlannedPurchase,
	WriteResultSchedule,
	WriteResultTransaction,
} from "./model";
import type {
	AcceptInvite,
	CreateGroup,
	CreateInvite,
	DeletedGroup,
	DevicePoll,
	DeviceRefresh,
	DeviceStart,
	DeviceTokens,
	ExclusionOutput,
	GrantList,
	GrantOutput,
	GrantRequest,
	GroupDetail,
	GroupList,
	GroupWrite,
	InboxItemOutput,
	InboxList,
	InboxMutation,
	InviteList,
	InviteWrite,
	LeftGroup,
	MemberList,
	PaymentTermsList,
	PolicyInput,
	PolicyOutput,
	PreviewInput,
	PreviewOutput,
	RemovedExclusion,
	RemovedMember,
	RevokedGrant,
	RevokedInvite,
	UpdateGroup,
	UpdateMemberRole,
	UpdatedMember,
} from "./model";
import {
	type WaypointRequestOptions,
	waypointAuthFetch,
	waypointBlobFetch,
	waypointFetch,
	waypointLogoutFetch,
	waypointStreamFetch,
} from "../waypoint-fetch.ts";

type Options = WaypointRequestOptions;
type Envelope<T, S extends number = number> = {
	data: T;
	status: S;
	headers: Headers;
};

// Orval's writable-shape helper: request bodies arrive as mutable values.
type IfEquals<X, Y, A = X, B = never> =
	(<T>() => T extends X ? 1 : 2) extends <T>() => T extends Y ? 1 : 2 ? A : B;
type WritableKeys<T> = {
	[P in keyof T]-?: IfEquals<
		{ [Q in P]: T[P] },
		{ -readonly [Q in P]: T[P] },
		P
	>;
}[keyof T];
type UnionToIntersection<U> = (
	U extends unknown ? (k: U) => void : never
) extends (k: infer I) => void
	? I
	: never;
type DistributeReadOnlyOverUnions<T> = T extends unknown
	? NonReadonly<T>
	: never;
type Writable<T> = Pick<T, WritableKeys<T>>;
type NonReadonly<T> = [T] extends [UnionToIntersection<T>]
	? {
			[P in keyof Writable<T>]: T[P] extends object
				? NonReadonly<NonNullable<T[P]>>
				: T[P];
		}
	: DistributeReadOnlyOverUnions<T>;

// One route table: the drift test reads the same paths and methods used below.
export const routes = {
	createAccount: { path: "/v1/accounts", method: "POST", json: true },
	listAccountBalances: {
		path: "/v1/accounts/balances",
		method: "GET",
		query: true,
	},
	deleteAccount: { path: "/v1/accounts/{id}", method: "DELETE" },
	updateAccount: { path: "/v1/accounts/{id}", method: "PATCH", json: true },
	listAmountPresets: { path: "/v1/amount-presets", method: "GET" },
	createAmountPreset: {
		path: "/v1/amount-presets",
		method: "POST",
		json: true,
	},
	moveAmountPreset: {
		path: "/v1/amount-presets/reorder",
		method: "POST",
		json: true,
	},
	deleteAmountPreset: { path: "/v1/amount-presets/{id}", method: "DELETE" },
	updateAmountPreset: {
		path: "/v1/amount-presets/{id}",
		method: "PATCH",
		json: true,
	},
	getAmountResolvers: { path: "/v1/amount-resolvers", method: "GET" },
	listAnalyses: { path: "/v1/analyses", method: "GET" },
	listAnalysisFindings: {
		path: "/v1/analysis-findings",
		method: "GET",
		query: true,
	},
	dismissAnalysisFinding: {
		path: "/v1/analysis-findings/{id}",
		method: "PATCH",
		json: true,
	},
	reviewAnalysisFinding: {
		path: "/v1/analysis-findings/{id}/feedback",
		method: "POST",
		json: true,
	},
	addPatternToExistingSchedule: {
		path: "/v1/analysis-findings/{id}/pattern-to-existing-schedule",
		method: "POST",
		json: true,
	},
	previewPatternToExistingSchedule: {
		path: "/v1/analysis-findings/{id}/pattern-to-existing-schedule-preview",
		method: "GET",
		query: true,
	},
	createPatternToNewSchedule: {
		path: "/v1/analysis-findings/{id}/pattern-to-new-schedule",
		method: "POST",
	},
	previewPatternToNewSchedule: {
		path: "/v1/analysis-findings/{id}/pattern-to-new-schedule-preview",
		method: "GET",
	},
	confirmTransferPair: {
		path: "/v1/analysis-findings/{id}/transfer-pair",
		method: "POST",
		json: true,
	},
	getBusinessLogo: { path: "/v1/assets/business-logos/{key}", method: "GET" },
	getBusinessLogoVersion: {
		path: "/v1/assets/business-logos/{key}/{version}",
		method: "GET",
	},
	changeAccountPassword: {
		path: "/v1/auth/change-password",
		method: "POST",
		json: true,
		auth: true,
	},
	logout: { path: "/v1/auth/logout", method: "POST" },
	getAccountProfile: { path: "/v1/auth/profile", method: "GET", auth: true },
	updateAccountProfile: {
		path: "/v1/auth/profile",
		method: "PATCH",
		json: true,
		auth: true,
	},
	getAuthSession: { path: "/v1/auth/session", method: "GET", auth: true },
	revokeAccountSession: {
		path: "/v1/auth/sessions",
		method: "DELETE",
		query: true,
		auth: true,
	},
	listAccountSessions: { path: "/v1/auth/sessions", method: "GET", auth: true },
	listCardStatements: {
		path: "/v1/card-statements",
		method: "GET",
		query: true,
	},
	saveStatementAllocation: {
		path: "/v1/card-statements/{id}/allocations",
		method: "POST",
		json: true,
	},
	listCheckpoints: { path: "/v1/checkpoints", method: "GET", query: true },
	createEvaluation: { path: "/v1/evaluations", method: "POST", json: true },
	listEvaluationSummary: { path: "/v1/evaluations/summary", method: "GET" },
	deleteEvaluation: { path: "/v1/evaluations/{instanceId}", method: "DELETE" },
	updateEvaluation: {
		path: "/v1/evaluations/{instanceId}",
		method: "PATCH",
		json: true,
	},
	getFinancialModel: { path: "/v1/financial-model", method: "GET" },
	buildFlowGraph: { path: "/v1/flows", method: "POST", json: true },
	listIntegrations: { path: "/v1/integrations", method: "GET" },
	getGmailAuthUrl: { path: "/v1/integrations/gmail/auth-url", method: "GET" },
	gmailOauthCallback: {
		path: "/v1/integrations/gmail/callback",
		method: "GET",
		query: true,
	},
	disconnectGmailCredential: {
		path: "/v1/integrations/gmail/credential",
		method: "DELETE",
	},
	getGmailCredential: {
		path: "/v1/integrations/gmail/credential",
		method: "GET",
	},
	setGmailLookback: {
		path: "/v1/integrations/gmail/lookback",
		method: "PUT",
		json: true,
	},
	listGmailReceipts: {
		path: "/v1/integrations/gmail/receipts",
		method: "GET",
		query: true,
	},
	reviewGmailReceipt: {
		path: "/v1/integrations/gmail/receipts/{id}",
		method: "PATCH",
		json: true,
	},
	scanGmailReceipts: { path: "/v1/integrations/gmail/scan", method: "POST" },
	createLoan: { path: "/v1/loans", method: "POST", json: true },
	updateLoan: { path: "/v1/loans/{id}", method: "PUT", json: true },
	importModel: { path: "/v1/model/import", method: "POST", json: true },
	savePaymentTerms: { path: "/v1/payment-terms", method: "POST", json: true },
	deletePaymentTerms: {
		path: "/v1/payment-terms/{accountId}",
		method: "DELETE",
	},
	getPinnedEvaluations: { path: "/v1/pinned-evaluations", method: "GET" },
	setPinnedEvaluations: {
		path: "/v1/pinned-evaluations",
		method: "PUT",
		json: true,
	},
	listPaymentTerms: { path: "/v1/payment-terms", method: "GET" },
	listPlannedPurchases: { path: "/v1/planned-purchases", method: "GET" },
	createPlannedPurchase: {
		path: "/v1/planned-purchases",
		method: "POST",
		json: true,
	},
	movePlannedPurchase: {
		path: "/v1/planned-purchases/reorder",
		method: "POST",
		json: true,
	},
	deletePlannedPurchase: {
		path: "/v1/planned-purchases/{id}",
		method: "DELETE",
	},
	updatePlannedPurchase: {
		path: "/v1/planned-purchases/{id}",
		method: "PATCH",
		json: true,
	},
	resolveCurrentPosition: { path: "/v1/position", method: "POST", json: true },
	projectDeterministic: {
		path: "/v1/projections/deterministic",
		method: "POST",
		json: true,
	},
	projectStochastic: {
		path: "/v1/projections/stochastic",
		method: "POST",
		json: true,
	},
	attachReceipt: { path: "/v1/receipts", method: "POST" },
	deleteReceipt: { path: "/v1/receipts/{id}", method: "DELETE" },
	getReceipt: { path: "/v1/receipts/{id}", method: "GET" },
	reviewReceipt: { path: "/v1/receipts/{id}", method: "PATCH", json: true },
	extractReceipt: { path: "/v1/receipts/{id}/extract", method: "POST" },
	getReceiptImage: {
		path: "/v1/receipts/{id}/image",
		method: "GET",
		query: true,
		blob: true,
	},
	replaceReceiptImage: { path: "/v1/receipts/{id}/image", method: "PUT" },
	getSafeSpendingSettings: {
		path: "/v1/safe-spending-settings",
		method: "GET",
	},
	setSafeSpendingSettings: {
		path: "/v1/safe-spending-settings",
		method: "PUT",
		json: true,
	},
	getSafeSpendingSummary: { path: "/v1/safe-spending-summary", method: "GET" },
	listSchedules: { path: "/v1/schedules", method: "GET", query: true },
	createSchedule: { path: "/v1/schedules", method: "POST", json: true },
	deleteSchedule: { path: "/v1/schedules/{id}", method: "DELETE" },
	amendSchedule: {
		path: "/v1/schedules/{id}/amend",
		method: "POST",
		json: true,
	},
	endScheduleWithTransaction: {
		path: "/v1/schedules/{id}/end-with-transaction",
		method: "POST",
		json: true,
	},
	moveSchedule: { path: "/v1/schedules/{id}/move", method: "POST", json: true },
	listScheduleOccurrences: {
		path: "/v1/schedules/{id}/occurrences",
		method: "GET",
		query: true,
	},
	rescheduleSchedule: {
		path: "/v1/schedules/{id}/reschedule",
		method: "POST",
		json: true,
	},
	setStatementAllocationState: {
		path: "/v1/statement-allocations/{id}",
		method: "PATCH",
		json: true,
	},
	getServerStatus: { path: "/v1/status", method: "GET" },
	triggerSimplefinSync: { path: "/v1/sync/simplefin", method: "POST" },
	listAccountLinks: { path: "/v1/sync/simplefin/accounts", method: "GET" },
	supersedeSimplefinAccount: {
		path: "/v1/sync/simplefin/accounts/{bridgeAccountId}/supersede",
		method: "POST",
		json: true,
	},
	disconnectSyncCredential: {
		path: "/v1/sync/simplefin/credential",
		method: "DELETE",
	},
	getSyncCredential: { path: "/v1/sync/simplefin/credential", method: "GET" },
	connectSyncCredential: {
		path: "/v1/sync/simplefin/credential",
		method: "POST",
		json: true,
	},
	listTransactions: { path: "/v1/transactions", method: "GET", query: true },
	recordTransaction: { path: "/v1/transactions", method: "POST", json: true },
	listTransactionCatalog: { path: "/v1/transactions/catalog", method: "GET" },
	deleteTransaction: { path: "/v1/transactions/{id}", method: "DELETE" },
	amendTransaction: {
		path: "/v1/transactions/{id}/amend",
		method: "POST",
		json: true,
	},
	categorizeTransaction: {
		path: "/v1/transactions/{id}/categorize",
		method: "POST",
		json: true,
	},
	claimOccurrence: {
		path: "/v1/transactions/{id}/claim",
		method: "POST",
		json: true,
	},
	listReceipts: { path: "/v1/transactions/{id}/receipts", method: "GET" },
	releaseOccurrence: { path: "/v1/transactions/{id}/release", method: "POST" },
	scheduleFromTransaction: {
		path: "/v1/transactions/{id}/schedule",
		method: "POST",
		json: true,
	},
	listSettleCandidates: {
		path: "/v1/transactions/{id}/settle-candidates",
		method: "GET",
	},
	listTransactionStatementPaymentSuggestions: {
		path: "/v1/transactions/{id}/statement-payment-suggestions",
		method: "GET",
	},
	listTransferLinks: { path: "/v1/transfer-links", method: "GET" },
	removeTransferLink: {
		path: "/v1/transfer-links/by-leg/{transactionId}",
		method: "DELETE",
	},
	listGroups: { path: "/v1/groups", method: "GET" },
	createGroup: { path: "/v1/groups", method: "POST", json: true },
	getGroup: { path: "/v1/groups/{groupId}", method: "GET" },
	updateGroup: { path: "/v1/groups/{groupId}", method: "PATCH", json: true },
	deleteGroup: { path: "/v1/groups/{groupId}", method: "DELETE" },
	leaveGroup: { path: "/v1/groups/{groupId}/leave", method: "POST" },
	listInvites: { path: "/v1/groups/{groupId}/invites", method: "GET" },
	createInvite: {
		path: "/v1/groups/{groupId}/invites",
		method: "POST",
		json: true,
	},
	revokeInvite: {
		path: "/v1/groups/{groupId}/invites/{inviteId}",
		method: "DELETE",
	},
	listMembers: { path: "/v1/groups/{groupId}/members", method: "GET" },
	updateMemberRole: {
		path: "/v1/groups/{groupId}/members/{accountId}",
		method: "PATCH",
		json: true,
	},
	removeMember: {
		path: "/v1/groups/{groupId}/members/{accountId}",
		method: "DELETE",
	},
	acceptInvite: { path: "/v1/invites/accept", method: "POST", json: true },
	getSharingPolicy: { path: "/v1/shared/policies/{groupId}", method: "GET" },
	setSharingPolicy: {
		path: "/v1/shared/policies/{groupId}",
		method: "PUT",
		json: true,
	},
	previewSharingPolicy: {
		path: "/v1/shared/policies/{groupId}/preview",
		method: "POST",
		json: true,
	},
	listSharingGrants: { path: "/v1/shared/grants", method: "GET" },
	grantSharedTransaction: {
		path: "/v1/shared/grants",
		method: "POST",
		json: true,
	},
	revokeSharedTransaction: {
		path: "/v1/shared/grants",
		method: "DELETE",
		json: true,
	},
	excludeSharedTransaction: {
		path: "/v1/shared/exclusions",
		method: "POST",
		json: true,
	},
	removeSharedExclusion: {
		path: "/v1/shared/exclusions",
		method: "DELETE",
		json: true,
	},
	listInbox: { path: "/v1/inbox", method: "GET" },
	acceptInboxShare: {
		path: "/v1/inbox/shares/accept",
		method: "POST",
		json: true,
	},
	declineInboxShare: {
		path: "/v1/inbox/shares/decline",
		method: "POST",
		json: true,
	},
	dismissInboxShare: {
		path: "/v1/inbox/shares/dismiss",
		method: "POST",
		json: true,
	},
	markInboxShareRead: {
		path: "/v1/inbox/shares/read",
		method: "POST",
		json: true,
	},
	deviceStart: { path: "/v1/auth/device/start", method: "POST" },
	devicePoll: { path: "/v1/auth/device/poll", method: "POST", json: true },
	deviceRefresh: {
		path: "/v1/auth/device/refresh",
		method: "POST",
		json: true,
	},
} as const satisfies Record<
	string,
	{
		path: string;
		method: string;
		query?: boolean;
		json?: boolean;
		auth?: boolean;
		blob?: boolean;
	}
>;

type Call = {
	args?: string[];
	params?: Record<string, unknown>;
	body?: unknown;
};

function withQuery(base: string, params?: Record<string, unknown>): string {
	const search = new URLSearchParams();
	for (const [key, value] of Object.entries(params ?? {})) {
		if (value !== undefined)
			search.append(key, value === null ? "null" : String(value));
	}
	const text = search.toString();
	return text ? `${base}?${text}` : base;
}

function jsonHeaders(options?: Options): Headers {
	const headers = new Headers(options?.headers);
	if (!headers.has("Content-Type"))
		headers.set("Content-Type", "application/json");
	return headers;
}

function urlFor(name: keyof typeof routes, ...args: string[]): string {
	return (routes[name].path as string).replace(
		/\{[^}]+\}/g,
		() => args.shift() ?? "",
	);
}

function request<T>(
	name: keyof typeof routes,
	options: Options | undefined,
	call: Call = {},
): Promise<T> {
	const route: {
		path: string;
		method: string;
		query?: boolean;
		json?: boolean;
		auth?: boolean;
		blob?: boolean;
	} = routes[name];
	let url = urlFor(name, ...(call.args ?? []));
	if (route.query) url = withQuery(url, call.params);
	const init: RequestInit = { ...options, method: route.method };
	if (route.json) init.headers = jsonHeaders(options);
	if ("body" in call) init.body = call.body as BodyInit | undefined;
	const transport: (url: string, init: RequestInit) => Promise<T> = route.auth
		? waypointAuthFetch
		: route.blob
			? waypointBlobFetch
			: waypointFetch;
	return transport(url, init);
}

/* Response types */
export type listGroupsResponseSuccess = Envelope<GroupList, 200>;
export type createGroupResponseSuccess = Envelope<GroupWrite, 200>;
export type getGroupResponseSuccess = Envelope<GroupDetail, 200>;
export type updateGroupResponseSuccess = Envelope<GroupWrite, 200>;
export type deleteGroupResponseSuccess = Envelope<DeletedGroup, 200>;
export type leaveGroupResponseSuccess = Envelope<LeftGroup, 200>;
export type listInvitesResponseSuccess = Envelope<InviteList, 200>;
export type createInviteResponseSuccess = Envelope<InviteWrite, 200>;
export type revokeInviteResponseSuccess = Envelope<RevokedInvite, 200>;
export type listMembersResponseSuccess = Envelope<MemberList, 200>;
export type updateMemberRoleResponseSuccess = Envelope<UpdatedMember, 200>;
export type removeMemberResponseSuccess = Envelope<RemovedMember, 200>;
export type acceptInviteResponseSuccess = Envelope<GroupWrite, 200>;
export type getSharingPolicyResponseSuccess = Envelope<PolicyOutput, 200>;
export type setSharingPolicyResponseSuccess = Envelope<PolicyOutput, 200>;
export type previewSharingPolicyResponseSuccess = Envelope<PreviewOutput, 200>;
export type listSharingGrantsResponseSuccess = Envelope<GrantList, 200>;
export type grantSharedTransactionResponseSuccess = Envelope<GrantOutput, 200>;
export type revokeSharedTransactionResponseSuccess = Envelope<
	RevokedGrant,
	200
>;
export type excludeSharedTransactionResponseSuccess = Envelope<
	ExclusionOutput,
	200
>;
export type removeSharedExclusionResponseSuccess = Envelope<
	RemovedExclusion,
	200
>;
export type listInboxResponseSuccess = Envelope<InboxList, 200>;
export type acceptInboxShareResponseSuccess = Envelope<InboxItemOutput, 200>;
export type declineInboxShareResponseSuccess = Envelope<InboxItemOutput, 200>;
export type dismissInboxShareResponseSuccess = Envelope<InboxItemOutput, 200>;
export type markInboxShareReadResponseSuccess = Envelope<InboxItemOutput, 200>;
export type deviceStartResponseSuccess = Envelope<DeviceStart, 200>;
export type devicePollResponseSuccess = Envelope<DeviceTokens, 200>;
export type deviceRefreshResponseSuccess = Envelope<DeviceTokens, 200>;
export type listPaymentTermsResponseSuccess = Envelope<PaymentTermsList, 200>;
export type createAccountResponseSuccess = Envelope<WriteResultAccount, 200>;
export type listAccountBalancesResponseSuccess = Envelope<
	AccountBalancesOutputBody,
	200
>;
export type deleteAccountResponseSuccess = Envelope<AccountDeleteBody, 200>;
export type updateAccountResponseSuccess = Envelope<WriteResultAccount, 200>;
export type listAmountPresetsResponseSuccess = Envelope<
	PresetListOutputBody,
	200
>;
export type createAmountPresetResponseSuccess = Envelope<
	PresetWriteResult,
	200
>;
export type moveAmountPresetResponseSuccess = Envelope<
	MoveAmountPresetResponse,
	200
>;
export type deleteAmountPresetResponseSuccess = Envelope<
	DeleteAmountPresetResponse,
	200
>;
export type updateAmountPresetResponseSuccess = Envelope<
	PresetWriteResult,
	200
>;
export type getAmountResolversResponseSuccess = Envelope<
	AmountResolversOutputBody,
	200
>;
export type listAnalysesResponseSuccess = Envelope<ListAnalysesResponse, 200>;
export type listAnalysisFindingsResponseSuccess = Envelope<
	AnalysisFindingsOutputBody,
	200
>;
export type dismissAnalysisFindingResponseSuccess = Envelope<
	DismissAnalysisFindingResponse,
	200
>;
export type reviewAnalysisFindingResponseSuccess = Envelope<
	ReviewAnalysisFindingResponse,
	200
>;
export type addPatternToExistingScheduleResponseSuccess = Envelope<
	AddPatternToExistingScheduleResponse,
	200
>;
export type previewPatternToExistingScheduleResponseSuccess = Envelope<
	PreviewPatternToExistingScheduleResponse,
	200
>;
export type createPatternToNewScheduleResponseSuccess = Envelope<
	CreatePatternToNewScheduleResponse,
	200
>;
export type previewPatternToNewScheduleResponseSuccess = Envelope<
	PreviewPatternToNewScheduleResponse,
	200
>;
export type confirmTransferPairResponseSuccess = Envelope<
	ConfirmTransferPairResponse,
	200
>;
export type getBusinessLogoResponse = Envelope<void, 302 | 404>;
export type getBusinessLogoVersionResponseSuccess = Envelope<Blob, 200>;
export type changeAccountPasswordResponseSuccess = Envelope<
	AccountPasswordChanged,
	200
>;
export type logoutResponseSuccess = Envelope<LogoutResponse, 200>;
export type getAccountProfileResponseSuccess = Envelope<AccountProfile, 200>;
export type updateAccountProfileResponseSuccess = Envelope<AccountProfile, 200>;
export type getAuthSessionResponseSuccess = Envelope<SessionResponse, 200>;
export type revokeAccountSessionResponseSuccess = Envelope<
	AccountSessionRevoked,
	200
>;
export type listAccountSessionsResponseSuccess = Envelope<AccountSessions, 200>;
export type listCardStatementsResponseSuccess = Envelope<
	CardStatementsOutputBody,
	200
>;
export type saveStatementAllocationResponseSuccess = Envelope<
	StatementAllocationOutputBody,
	200
>;
export type listCheckpointsResponseSuccess = Envelope<
	CheckpointListOutputBody,
	200
>;
export type createEvaluationResponseSuccess = Envelope<
	WriteResultEvaluationUpdate,
	200
>;
export type listEvaluationSummaryResponseSuccess = Envelope<
	EvaluationSummaryOutputBody,
	200
>;
export type deleteEvaluationResponseSuccess = Envelope<ReorderOutputBody, 200>;
export type updateEvaluationResponseSuccess = Envelope<
	WriteResultEvaluationUpdate,
	200
>;
export type getFinancialModelResponseSuccess = Envelope<
	FinancialModelResponse,
	200
>;
export type buildFlowGraphResponseSuccess = Envelope<FlowsOutputBody, 200>;
export type listIntegrationsResponseSuccess = Envelope<
	IntegrationListOutputBody,
	200
>;
export type getGmailAuthUrlResponseSuccess = Envelope<
	GmailAuthURLOutputBody,
	200
>;
export type gmailOauthCallbackResponse = Envelope<void, 302>;
export type disconnectGmailCredentialResponseSuccess = Envelope<
	GmailCredentialBody,
	200
>;
export type getGmailCredentialResponseSuccess = Envelope<
	GmailCredentialBody,
	200
>;
export type setGmailLookbackResponseSuccess = Envelope<
	GmailCredentialBody,
	200
>;
export type listGmailReceiptsResponseSuccess = Envelope<
	GmailReceiptsOutputBody,
	200
>;
export type reviewGmailReceiptResponseSuccess = Envelope<
	GmailReceiptOutputBody,
	200
>;
export type scanGmailReceiptsResponseSuccess = Envelope<ScanSummary, 200>;
export type createLoanResponseSuccess = Envelope<WriteResultAccount, 200>;
export type updateLoanResponseSuccess = Envelope<WriteResultAccount, 200>;
export type importModelResponseSuccess = Envelope<ImportModelOutputBody, 200>;
export type savePaymentTermsResponseSuccess = Envelope<
	WriteResultPaymentTerms,
	200
>;
export type deletePaymentTermsResponseSuccess = Envelope<
	ReorderOutputBody,
	200
>;
export type getPinnedEvaluationsResponseSuccess = Envelope<
	PinnedEvaluationsOutputBody,
	200
>;
export type setPinnedEvaluationsResponseSuccess = Envelope<
	PinnedEvaluationsOutputBody,
	200
>;
export type listPlannedPurchasesResponseSuccess = Envelope<
	ListPlannedPurchasesResponse,
	200
>;
export type createPlannedPurchaseResponseSuccess = Envelope<
	WriteResultPlannedPurchase,
	200
>;
export type movePlannedPurchaseResponseSuccess = Envelope<
	ReorderOutputBody,
	200
>;
export type deletePlannedPurchaseResponseSuccess = Envelope<
	ReorderOutputBody,
	200
>;
export type updatePlannedPurchaseResponseSuccess = Envelope<
	WriteResultPlannedPurchase,
	200
>;
export type resolveCurrentPositionResponseSuccess = Envelope<
	PositionOutputBody,
	200
>;
export type projectDeterministicResponseSuccess = Envelope<
	DeterministicOutputBody,
	200
>;
export type projectStochasticResponseSuccess = Envelope<string, 200>;
export type attachReceiptResponseSuccess = Envelope<ReceiptOutputBody, 200>;
export type deleteReceiptResponseSuccess = Envelope<DeleteReceiptResponse, 200>;
export type getReceiptResponseSuccess = Envelope<ReceiptOutputBody, 200>;
export type reviewReceiptResponseSuccess = Envelope<ReceiptOutputBody, 200>;
export type extractReceiptResponseSuccess = Envelope<ReceiptOutputBody, 200>;
export type getReceiptImageResponseSuccess = Envelope<Blob, 200>;
export type replaceReceiptImageResponseSuccess = Envelope<
	ReceiptOutputBody,
	200
>;
export type getSafeSpendingSettingsResponseSuccess = Envelope<
	SafeSpendingOutputBody,
	200
>;
export type setSafeSpendingSettingsResponseSuccess = Envelope<
	SafeSpendingOutputBody,
	200
>;
export type getSafeSpendingSummaryResponseSuccess = Envelope<
	SafeSpendingSummary,
	200
>;
export type listSchedulesResponseSuccess = Envelope<
	ScheduleListOutputBody,
	200
>;
export type createScheduleResponseSuccess = Envelope<WriteResultSchedule, 200>;
export type deleteScheduleResponseSuccess = Envelope<ReorderOutputBody, 200>;
export type amendScheduleResponseSuccess = Envelope<WriteResultSchedule, 200>;
export type endScheduleWithTransactionResponseSuccess = Envelope<
	ScheduleEndOutputBody,
	200
>;
export type moveScheduleResponseSuccess = Envelope<ReorderOutputBody, 200>;
export type listScheduleOccurrencesResponseSuccess = Envelope<
	ScheduleOccurrencesOutputBody,
	200
>;
export type rescheduleScheduleResponseSuccess = Envelope<
	WriteResultSchedule,
	200
>;
export type setStatementAllocationStateResponseSuccess = Envelope<
	StatementAllocationOutputBody,
	200
>;
export type getServerStatusResponseSuccess = Envelope<StatusOutputBody, 200>;
export type triggerSimplefinSyncResponseSuccess = Envelope<SyncOutputBody, 200>;
export type listAccountLinksResponseSuccess = Envelope<LinkListOutputBody, 200>;
export type supersedeSimplefinAccountResponseSuccess = Envelope<
	SupersedeOutputBody,
	200
>;
export type disconnectSyncCredentialResponseSuccess = Envelope<
	SyncCredentialBody,
	200
>;
export type getSyncCredentialResponseSuccess = Envelope<
	SyncCredentialBody,
	200
>;
export type connectSyncCredentialResponseSuccess = Envelope<
	SyncCredentialBody,
	200
>;
export type listTransactionsResponseSuccess = Envelope<
	TransactionListOutputBody,
	200
>;
export type recordTransactionResponseSuccess = Envelope<
	WriteResultTransaction,
	200
>;
export type listTransactionCatalogResponseSuccess = Envelope<
	TransactionCatalogOutputBody,
	200
>;
export type deleteTransactionResponseSuccess = Envelope<ReorderOutputBody, 200>;
export type amendTransactionResponseSuccess = Envelope<
	WriteResultTransaction,
	200
>;
export type categorizeTransactionResponseSuccess = Envelope<
	TransactionCategoryOutputBody,
	200
>;
export type claimOccurrenceResponseSuccess = Envelope<
	WriteResultTransaction,
	200
>;
export type listReceiptsResponseSuccess = Envelope<ListReceiptsResponse, 200>;
export type releaseOccurrenceResponseSuccess = Envelope<
	WriteResultTransaction,
	200
>;
export type scheduleFromTransactionResponseSuccess = Envelope<
	WriteResultSchedule,
	200
>;
export type listSettleCandidatesResponseSuccess = Envelope<
	SettleCandidatesOutputBody,
	200
>;
export type listTransactionStatementPaymentSuggestionsResponseSuccess =
	Envelope<StatementPaymentSuggestionsOutputBody, 200>;
export type listTransferLinksResponseSuccess = Envelope<
	ListTransferLinksResponse,
	200
>;
export type removeTransferLinkResponseSuccess = Envelope<
	RemoveTransferLinkResponse,
	200
>;

/* Operations */
export const createAccount = (
	accountBody: NonReadonly<AccountBody>,
	options?: Options,
) =>
	request<createAccountResponseSuccess>("createAccount", options, {
		body: JSON.stringify(accountBody),
	});
export const listAccountBalances = (
	params?: ListAccountBalancesParams,
	options?: Options,
) =>
	request<listAccountBalancesResponseSuccess>("listAccountBalances", options, {
		params,
	});
export const deleteAccount = (id: string, options?: Options) =>
	request<deleteAccountResponseSuccess>("deleteAccount", options, {
		args: [id],
	});
export const updateAccount = (
	id: string,
	accountBody: NonReadonly<AccountBody>,
	options?: Options,
) =>
	request<updateAccountResponseSuccess>("updateAccount", options, {
		args: [id],
		body: JSON.stringify(accountBody),
	});
export const listAmountPresets = (options?: Options) =>
	request<listAmountPresetsResponseSuccess>("listAmountPresets", options);
export const createAmountPreset = (
	amountPreset: NonReadonly<AmountPreset>,
	options?: Options,
) =>
	request<createAmountPresetResponseSuccess>("createAmountPreset", options, {
		body: JSON.stringify(amountPreset),
	});
export const moveAmountPreset = (
	moveAmountPresetRequest: NonReadonly<MoveAmountPresetRequest>,
	options?: Options,
) =>
	request<moveAmountPresetResponseSuccess>("moveAmountPreset", options, {
		body: JSON.stringify(moveAmountPresetRequest),
	});
export const deleteAmountPreset = (id: string, options?: Options) =>
	request<deleteAmountPresetResponseSuccess>("deleteAmountPreset", options, {
		args: [id],
	});
export const updateAmountPreset = (
	id: string,
	amountPreset: NonReadonly<AmountPreset>,
	options?: Options,
) =>
	request<updateAmountPresetResponseSuccess>("updateAmountPreset", options, {
		args: [id],
		body: JSON.stringify(amountPreset),
	});
export const getAmountResolvers = (options?: Options) =>
	request<getAmountResolversResponseSuccess>("getAmountResolvers", options);
export const listAnalyses = (options?: Options) =>
	request<listAnalysesResponseSuccess>("listAnalyses", options);
export const listAnalysisFindings = (
	params?: ListAnalysisFindingsParams,
	options?: Options,
) =>
	request<listAnalysisFindingsResponseSuccess>(
		"listAnalysisFindings",
		options,
		{ params },
	);
export const dismissAnalysisFinding = (
	id: string,
	dismissAnalysisFindingRequest: NonReadonly<DismissAnalysisFindingRequest>,
	options?: Options,
) =>
	request<dismissAnalysisFindingResponseSuccess>(
		"dismissAnalysisFinding",
		options,
		{ args: [id], body: JSON.stringify(dismissAnalysisFindingRequest) },
	);
export const reviewAnalysisFinding = (
	id: string,
	analysisFeedbackInput: NonReadonly<AnalysisFeedbackInput>,
	options?: Options,
) =>
	request<reviewAnalysisFindingResponseSuccess>(
		"reviewAnalysisFinding",
		options,
		{ args: [id], body: JSON.stringify(analysisFeedbackInput) },
	);
export const addPatternToExistingSchedule = (
	id: string,
	addPatternToExistingScheduleRequest: NonReadonly<AddPatternToExistingScheduleRequest>,
	options?: Options,
) =>
	request<addPatternToExistingScheduleResponseSuccess>(
		"addPatternToExistingSchedule",
		options,
		{ args: [id], body: JSON.stringify(addPatternToExistingScheduleRequest) },
	);
export const previewPatternToExistingSchedule = (
	id: string,
	params?: PreviewPatternToExistingScheduleParams,
	options?: Options,
) =>
	request<previewPatternToExistingScheduleResponseSuccess>(
		"previewPatternToExistingSchedule",
		options,
		{ args: [id], params },
	);
export const createPatternToNewSchedule = (id: string, options?: Options) =>
	request<createPatternToNewScheduleResponseSuccess>(
		"createPatternToNewSchedule",
		options,
		{ args: [id] },
	);
export const previewPatternToNewSchedule = (id: string, options?: Options) =>
	request<previewPatternToNewScheduleResponseSuccess>(
		"previewPatternToNewSchedule",
		options,
		{ args: [id] },
	);
export const confirmTransferPair = (
	id: string,
	confirmTransferPairRequest: NonReadonly<ConfirmTransferPairRequest>,
	options?: Options,
) =>
	request<confirmTransferPairResponseSuccess>("confirmTransferPair", options, {
		args: [id],
		body: JSON.stringify(confirmTransferPairRequest),
	});
export const getBusinessLogo = (key: string, options?: Options) =>
	request<getBusinessLogoResponse>("getBusinessLogo", options, { args: [key] });
export const getBusinessLogoVersion = (
	key: string,
	version: string,
	options?: Options,
) =>
	request<getBusinessLogoVersionResponseSuccess>(
		"getBusinessLogoVersion",
		options,
		{ args: [key, version] },
	);
export const changeAccountPassword = (
	accountPasswordChange: NonReadonly<AccountPasswordChange>,
	options?: Options,
) =>
	request<changeAccountPasswordResponseSuccess>(
		"changeAccountPassword",
		options,
		{ body: JSON.stringify(accountPasswordChange) },
	);
export const logout = (options?: Options) =>
	waypointLogoutFetch<logoutResponseSuccess>(urlFor("logout"), {
		...options,
		method: "POST",
	});
export const getAccountProfile = (options?: Options) =>
	request<getAccountProfileResponseSuccess>("getAccountProfile", options);
export const updateAccountProfile = (
	accountProfileUpdate: NonReadonly<AccountProfileUpdate>,
	options?: Options,
) =>
	request<updateAccountProfileResponseSuccess>(
		"updateAccountProfile",
		options,
		{ body: JSON.stringify(accountProfileUpdate) },
	);
export const getAuthSession = (options?: Options) =>
	request<getAuthSessionResponseSuccess>("getAuthSession", options);
export const revokeAccountSession = (
	params: RevokeAccountSessionParams,
	options?: Options,
) =>
	request<revokeAccountSessionResponseSuccess>(
		"revokeAccountSession",
		options,
		{ params },
	);
export const listAccountSessions = (options?: Options) =>
	request<listAccountSessionsResponseSuccess>("listAccountSessions", options);
export const listCardStatements = (
	params?: ListCardStatementsParams,
	options?: Options,
) =>
	request<listCardStatementsResponseSuccess>("listCardStatements", options, {
		params,
	});
export const saveStatementAllocation = (
	id: string,
	statementAllocationInputBody: NonReadonly<StatementAllocationInputBody>,
	options?: Options,
) =>
	request<saveStatementAllocationResponseSuccess>(
		"saveStatementAllocation",
		options,
		{ args: [id], body: JSON.stringify(statementAllocationInputBody) },
	);
export const listCheckpoints = (
	params?: ListCheckpointsParams,
	options?: Options,
) =>
	request<listCheckpointsResponseSuccess>("listCheckpoints", options, {
		params,
	});
export const createEvaluation = (
	evaluationUpdate: NonReadonly<EvaluationUpdate>,
	options?: Options,
) =>
	request<createEvaluationResponseSuccess>("createEvaluation", options, {
		body: JSON.stringify(evaluationUpdate),
	});
export const listEvaluationSummary = (options?: Options) =>
	request<listEvaluationSummaryResponseSuccess>(
		"listEvaluationSummary",
		options,
	);
export const deleteEvaluation = (instanceId: string, options?: Options) =>
	request<deleteEvaluationResponseSuccess>("deleteEvaluation", options, {
		args: [instanceId],
	});
export const updateEvaluation = (
	instanceId: string,
	evaluationUpdate: NonReadonly<EvaluationUpdate>,
	options?: Options,
) =>
	request<updateEvaluationResponseSuccess>("updateEvaluation", options, {
		args: [instanceId],
		body: JSON.stringify(evaluationUpdate),
	});
export const getFinancialModel = (options?: Options) =>
	request<getFinancialModelResponseSuccess>("getFinancialModel", options);
export const buildFlowGraph = (
	projectionRequestBody: NonReadonly<ProjectionRequestBody>,
	options?: Options,
) =>
	request<buildFlowGraphResponseSuccess>("buildFlowGraph", options, {
		body: JSON.stringify(projectionRequestBody),
	});
export const listIntegrations = (options?: Options) =>
	request<listIntegrationsResponseSuccess>("listIntegrations", options);
export const getGmailAuthUrl = (options?: Options) =>
	request<getGmailAuthUrlResponseSuccess>("getGmailAuthUrl", options);
export const gmailOauthCallback = (
	params?: GmailOauthCallbackParams,
	options?: Options,
) =>
	request<gmailOauthCallbackResponse>("gmailOauthCallback", options, {
		params,
	});
export const disconnectGmailCredential = (options?: Options) =>
	request<disconnectGmailCredentialResponseSuccess>(
		"disconnectGmailCredential",
		options,
	);
export const getGmailCredential = (options?: Options) =>
	request<getGmailCredentialResponseSuccess>("getGmailCredential", options);
export const setGmailLookback = (
	gmailLookbackInputBody: NonReadonly<GmailLookbackInputBody>,
	options?: Options,
) =>
	request<setGmailLookbackResponseSuccess>("setGmailLookback", options, {
		body: JSON.stringify(gmailLookbackInputBody),
	});
export const listGmailReceipts = (
	params?: ListGmailReceiptsParams,
	options?: Options,
) =>
	request<listGmailReceiptsResponseSuccess>("listGmailReceipts", options, {
		params,
	});
export const reviewGmailReceipt = (
	id: string,
	gmailReviewInputBody: NonReadonly<GmailReviewInputBody>,
	options?: Options,
) =>
	request<reviewGmailReceiptResponseSuccess>("reviewGmailReceipt", options, {
		args: [id],
		body: JSON.stringify(gmailReviewInputBody),
	});
export const scanGmailReceipts = (options?: Options) =>
	request<scanGmailReceiptsResponseSuccess>("scanGmailReceipts", options);
export const createLoan = (
	loanTerms: NonReadonly<LoanTerms>,
	options?: Options,
) =>
	request<createLoanResponseSuccess>("createLoan", options, {
		body: JSON.stringify(loanTerms),
	});
export const updateLoan = (
	id: string,
	loanTerms: NonReadonly<LoanTerms>,
	options?: Options,
) =>
	request<updateLoanResponseSuccess>("updateLoan", options, {
		args: [id],
		body: JSON.stringify(loanTerms),
	});
export const importModel = (
	importModelBody: NonReadonly<ImportModelBody>,
	options?: Options,
) =>
	request<importModelResponseSuccess>("importModel", options, {
		body: JSON.stringify(importModelBody),
	});
export const savePaymentTerms = (
	termsBody: NonReadonly<TermsBody>,
	options?: Options,
) =>
	request<savePaymentTermsResponseSuccess>("savePaymentTerms", options, {
		body: JSON.stringify(termsBody),
	});
export const deletePaymentTerms = (accountId: string, options?: Options) =>
	request<deletePaymentTermsResponseSuccess>("deletePaymentTerms", options, {
		args: [accountId],
	});
export const getPinnedEvaluations = (options?: Options) =>
	request<getPinnedEvaluationsResponseSuccess>("getPinnedEvaluations", options);
export const setPinnedEvaluations = (
	pinnedEvaluationsInputBody: NonReadonly<PinnedEvaluationsInputBody>,
	options?: Options,
) =>
	request<setPinnedEvaluationsResponseSuccess>(
		"setPinnedEvaluations",
		options,
		{ body: JSON.stringify(pinnedEvaluationsInputBody) },
	);
export const listPaymentTerms = (options?: Options) =>
	request<listPaymentTermsResponseSuccess>("listPaymentTerms", options);
export const listPlannedPurchases = (options?: Options) =>
	request<listPlannedPurchasesResponseSuccess>("listPlannedPurchases", options);
export const createPlannedPurchase = (
	plannedPurchaseBody: NonReadonly<PlannedPurchaseBody>,
	options?: Options,
) =>
	request<createPlannedPurchaseResponseSuccess>(
		"createPlannedPurchase",
		options,
		{ body: JSON.stringify(plannedPurchaseBody) },
	);
export const movePlannedPurchase = (
	reorderInputBody: NonReadonly<ReorderInputBody>,
	options?: Options,
) =>
	request<movePlannedPurchaseResponseSuccess>("movePlannedPurchase", options, {
		body: JSON.stringify(reorderInputBody),
	});
export const deletePlannedPurchase = (id: string, options?: Options) =>
	request<deletePlannedPurchaseResponseSuccess>(
		"deletePlannedPurchase",
		options,
		{ args: [id] },
	);
export const updatePlannedPurchase = (
	id: string,
	plannedPurchaseBody: NonReadonly<PlannedPurchaseBody>,
	options?: Options,
) =>
	request<updatePlannedPurchaseResponseSuccess>(
		"updatePlannedPurchase",
		options,
		{ args: [id], body: JSON.stringify(plannedPurchaseBody) },
	);
export const resolveCurrentPosition = (
	positionRequestBody: NonReadonly<PositionRequestBody>,
	options?: Options,
) =>
	request<resolveCurrentPositionResponseSuccess>(
		"resolveCurrentPosition",
		options,
		{ body: JSON.stringify(positionRequestBody) },
	);
export const projectDeterministic = (
	projectionRequestBody: NonReadonly<ProjectionRequestBody>,
	options?: Options,
) =>
	request<projectDeterministicResponseSuccess>(
		"projectDeterministic",
		options,
		{ body: JSON.stringify(projectionRequestBody) },
	);
export const projectStochastic = (
	stochasticRequest: NonReadonly<StochasticRequest>,
	options?: Options,
) =>
	waypointStreamFetch<projectStochasticResponseSuccess>(
		urlFor("projectStochastic"),
		{
			...options,
			method: "POST",
			headers: jsonHeaders(options),
			body: JSON.stringify(stochasticRequest),
		},
	);
export const attachReceipt = (
	attachReceiptBody?: AttachReceiptBody,
	options?: Options,
) => {
	let form: FormData | undefined;
	if (attachReceiptBody !== undefined) {
		const body = attachReceiptBody;
		const data = new FormData();
		if (body.image !== undefined) data.append("image", body.image);
		if (body.transactionId !== undefined)
			data.append("transactionId", body.transactionId);
		form = data;
	}
	return request<attachReceiptResponseSuccess>("attachReceipt", options, {
		body: form,
	});
};
export const deleteReceipt = (id: string, options?: Options) =>
	request<deleteReceiptResponseSuccess>("deleteReceipt", options, {
		args: [id],
	});
export const getReceipt = (id: string, options?: Options) =>
	request<getReceiptResponseSuccess>("getReceipt", options, { args: [id] });
export const reviewReceipt = (
	id: string,
	reviewReceiptRequest: NonReadonly<ReviewReceiptRequest>,
	options?: Options,
) =>
	request<reviewReceiptResponseSuccess>("reviewReceipt", options, {
		args: [id],
		body: JSON.stringify(reviewReceiptRequest),
	});
export const extractReceipt = (id: string, options?: Options) =>
	request<extractReceiptResponseSuccess>("extractReceipt", options, {
		args: [id],
	});
export const getReceiptImage = (
	id: string,
	params?: GetReceiptImageParams,
	options?: Options,
) =>
	request<getReceiptImageResponseSuccess>("getReceiptImage", options, {
		args: [id],
		params,
	});
export const replaceReceiptImage = (
	id: string,
	replaceReceiptImageBody?: ReplaceReceiptImageBody,
	options?: Options,
) => {
	let form: FormData | undefined;
	if (replaceReceiptImageBody !== undefined) {
		const body = replaceReceiptImageBody;
		const data = new FormData();
		if (body.image !== undefined) data.append("image", body.image);
		if (body.revision !== undefined)
			data.append("revision", body.revision.toString());
		form = data;
	}
	return request<replaceReceiptImageResponseSuccess>(
		"replaceReceiptImage",
		options,
		{ args: [id], body: form },
	);
};
export const getSafeSpendingSettings = (options?: Options) =>
	request<getSafeSpendingSettingsResponseSuccess>(
		"getSafeSpendingSettings",
		options,
	);
export const setSafeSpendingSettings = (
	safeSpendingBody: NonReadonly<SafeSpendingBody>,
	options?: Options,
) =>
	request<setSafeSpendingSettingsResponseSuccess>(
		"setSafeSpendingSettings",
		options,
		{ body: JSON.stringify(safeSpendingBody) },
	);
export const getSafeSpendingSummary = (options?: Options) =>
	request<getSafeSpendingSummaryResponseSuccess>(
		"getSafeSpendingSummary",
		options,
	);
export const listSchedules = (
	params?: ListSchedulesParams,
	options?: Options,
) =>
	request<listSchedulesResponseSuccess>("listSchedules", options, { params });
export const createSchedule = (
	scheduleCreateBody: NonReadonly<ScheduleCreateBody>,
	options?: Options,
) =>
	request<createScheduleResponseSuccess>("createSchedule", options, {
		body: JSON.stringify(scheduleCreateBody),
	});
export const deleteSchedule = (id: string, options?: Options) =>
	request<deleteScheduleResponseSuccess>("deleteSchedule", options, {
		args: [id],
	});
export const amendSchedule = (
	id: string,
	scheduleAmendBody: NonReadonly<ScheduleAmendBody>,
	options?: Options,
) =>
	request<amendScheduleResponseSuccess>("amendSchedule", options, {
		args: [id],
		body: JSON.stringify(scheduleAmendBody),
	});
export const endScheduleWithTransaction = (
	id: string,
	scheduleEndBody: NonReadonly<ScheduleEndBody>,
	options?: Options,
) =>
	request<endScheduleWithTransactionResponseSuccess>(
		"endScheduleWithTransaction",
		options,
		{ args: [id], body: JSON.stringify(scheduleEndBody) },
	);
export const moveSchedule = (
	id: string,
	moveScheduleRequest: NonReadonly<MoveScheduleRequest>,
	options?: Options,
) =>
	request<moveScheduleResponseSuccess>("moveSchedule", options, {
		args: [id],
		body: JSON.stringify(moveScheduleRequest),
	});
export const listScheduleOccurrences = (
	id: string,
	params?: ListScheduleOccurrencesParams,
	options?: Options,
) =>
	request<listScheduleOccurrencesResponseSuccess>(
		"listScheduleOccurrences",
		options,
		{ args: [id], params },
	);
export const rescheduleSchedule = (
	id: string,
	scheduleRescheduleBody: NonReadonly<ScheduleRescheduleBody>,
	options?: Options,
) =>
	request<rescheduleScheduleResponseSuccess>("rescheduleSchedule", options, {
		args: [id],
		body: JSON.stringify(scheduleRescheduleBody),
	});
export const setStatementAllocationState = (
	id: string,
	setStatementAllocationStateRequest: NonReadonly<SetStatementAllocationStateRequest>,
	options?: Options,
) =>
	request<setStatementAllocationStateResponseSuccess>(
		"setStatementAllocationState",
		options,
		{ args: [id], body: JSON.stringify(setStatementAllocationStateRequest) },
	);
export const getServerStatus = (options?: Options) =>
	request<getServerStatusResponseSuccess>("getServerStatus", options);
export const triggerSimplefinSync = (options?: Options) =>
	request<triggerSimplefinSyncResponseSuccess>("triggerSimplefinSync", options);
export const listAccountLinks = (options?: Options) =>
	request<listAccountLinksResponseSuccess>("listAccountLinks", options);
export const supersedeSimplefinAccount = (
	bridgeAccountId: string,
	supersedeInputBody: NonReadonly<SupersedeInputBody>,
	options?: Options,
) =>
	request<supersedeSimplefinAccountResponseSuccess>(
		"supersedeSimplefinAccount",
		options,
		{ args: [bridgeAccountId], body: JSON.stringify(supersedeInputBody) },
	);
export const disconnectSyncCredential = (options?: Options) =>
	request<disconnectSyncCredentialResponseSuccess>(
		"disconnectSyncCredential",
		options,
	);
export const getSyncCredential = (options?: Options) =>
	request<getSyncCredentialResponseSuccess>("getSyncCredential", options);
export const connectSyncCredential = (
	syncCredentialInputBody: NonReadonly<SyncCredentialInputBody>,
	options?: Options,
) =>
	request<connectSyncCredentialResponseSuccess>(
		"connectSyncCredential",
		options,
		{ body: JSON.stringify(syncCredentialInputBody) },
	);
export const listTransactions = (
	params?: ListTransactionsParams,
	options?: Options,
) =>
	request<listTransactionsResponseSuccess>("listTransactions", options, {
		params,
	});
export const recordTransaction = (
	transactionRecordBody: NonReadonly<TransactionRecordBody>,
	options?: Options,
) =>
	request<recordTransactionResponseSuccess>("recordTransaction", options, {
		body: JSON.stringify(transactionRecordBody),
	});
export const listTransactionCatalog = (options?: Options) =>
	request<listTransactionCatalogResponseSuccess>(
		"listTransactionCatalog",
		options,
	);
export const deleteTransaction = (id: string, options?: Options) =>
	request<deleteTransactionResponseSuccess>("deleteTransaction", options, {
		args: [id],
	});
export const amendTransaction = (
	id: string,
	transactionAmendBody: NonReadonly<TransactionAmendBody>,
	options?: Options,
) =>
	request<amendTransactionResponseSuccess>("amendTransaction", options, {
		args: [id],
		body: JSON.stringify(transactionAmendBody),
	});
export const categorizeTransaction = (
	id: string,
	transactionCategoryBody: NonReadonly<TransactionCategoryBody>,
	options?: Options,
) =>
	request<categorizeTransactionResponseSuccess>(
		"categorizeTransaction",
		options,
		{ args: [id], body: JSON.stringify(transactionCategoryBody) },
	);
export const claimOccurrence = (
	id: string,
	transactionClaimBody: NonReadonly<TransactionClaimBody>,
	options?: Options,
) =>
	request<claimOccurrenceResponseSuccess>("claimOccurrence", options, {
		args: [id],
		body: JSON.stringify(transactionClaimBody),
	});
export const listReceipts = (id: string, options?: Options) =>
	request<listReceiptsResponseSuccess>("listReceipts", options, { args: [id] });
export const releaseOccurrence = (id: string, options?: Options) =>
	request<releaseOccurrenceResponseSuccess>("releaseOccurrence", options, {
		args: [id],
	});
export const scheduleFromTransaction = (
	id: string,
	scheduleFromTransactionBody: NonReadonly<ScheduleFromTransactionBody>,
	options?: Options,
) =>
	request<scheduleFromTransactionResponseSuccess>(
		"scheduleFromTransaction",
		options,
		{ args: [id], body: JSON.stringify(scheduleFromTransactionBody) },
	);
export const listSettleCandidates = (id: string, options?: Options) =>
	request<listSettleCandidatesResponseSuccess>(
		"listSettleCandidates",
		options,
		{ args: [id] },
	);
export const listTransactionStatementPaymentSuggestions = (
	id: string,
	options?: Options,
) =>
	request<listTransactionStatementPaymentSuggestionsResponseSuccess>(
		"listTransactionStatementPaymentSuggestions",
		options,
		{ args: [id] },
	);
export const listTransferLinks = (options?: Options) =>
	request<listTransferLinksResponseSuccess>("listTransferLinks", options);
export const removeTransferLink = (transactionId: string, options?: Options) =>
	request<removeTransferLinkResponseSuccess>("removeTransferLink", options, {
		args: [transactionId],
	});

export const listGroups = (options?: Options) =>
	request<listGroupsResponseSuccess>("listGroups", options);
export const createGroup = (
	createGroup: NonReadonly<CreateGroup>,
	options?: Options,
) =>
	request<createGroupResponseSuccess>("createGroup", options, {
		body: JSON.stringify(createGroup),
	});
export const getGroup = (groupId: string, options?: Options) =>
	request<getGroupResponseSuccess>("getGroup", options, { args: [groupId] });
export const updateGroup = (
	groupId: string,
	updateGroup: NonReadonly<UpdateGroup>,
	options?: Options,
) =>
	request<updateGroupResponseSuccess>("updateGroup", options, {
		args: [groupId],
		body: JSON.stringify(updateGroup),
	});
export const deleteGroup = (groupId: string, options?: Options) =>
	request<deleteGroupResponseSuccess>("deleteGroup", options, {
		args: [groupId],
	});
export const leaveGroup = (groupId: string, options?: Options) =>
	request<leaveGroupResponseSuccess>("leaveGroup", options, {
		args: [groupId],
	});
export const listInvites = (groupId: string, options?: Options) =>
	request<listInvitesResponseSuccess>("listInvites", options, {
		args: [groupId],
	});
export const createInvite = (
	groupId: string,
	createInvite: NonReadonly<CreateInvite>,
	options?: Options,
) =>
	request<createInviteResponseSuccess>("createInvite", options, {
		args: [groupId],
		body: JSON.stringify(createInvite),
	});
export const revokeInvite = (
	groupId: string,
	inviteId: string,
	options?: Options,
) =>
	request<revokeInviteResponseSuccess>("revokeInvite", options, {
		args: [groupId, inviteId],
	});
export const listMembers = (groupId: string, options?: Options) =>
	request<listMembersResponseSuccess>("listMembers", options, {
		args: [groupId],
	});
export const updateMemberRole = (
	groupId: string,
	accountId: string,
	updateMemberRole: NonReadonly<UpdateMemberRole>,
	options?: Options,
) =>
	request<updateMemberRoleResponseSuccess>("updateMemberRole", options, {
		args: [groupId, accountId],
		body: JSON.stringify(updateMemberRole),
	});
export const removeMember = (
	groupId: string,
	accountId: string,
	options?: Options,
) =>
	request<removeMemberResponseSuccess>("removeMember", options, {
		args: [groupId, accountId],
	});
export const acceptInvite = (
	acceptInvite: NonReadonly<AcceptInvite>,
	options?: Options,
) =>
	request<acceptInviteResponseSuccess>("acceptInvite", options, {
		body: JSON.stringify(acceptInvite),
	});
export const getSharingPolicy = (groupId: string, options?: Options) =>
	request<getSharingPolicyResponseSuccess>("getSharingPolicy", options, {
		args: [groupId],
	});
export const setSharingPolicy = (
	groupId: string,
	policyInput: NonReadonly<PolicyInput>,
	options?: Options,
) =>
	request<setSharingPolicyResponseSuccess>("setSharingPolicy", options, {
		args: [groupId],
		body: JSON.stringify(policyInput),
	});
export const previewSharingPolicy = (
	groupId: string,
	previewInput: NonReadonly<PreviewInput>,
	options?: Options,
) =>
	request<previewSharingPolicyResponseSuccess>(
		"previewSharingPolicy",
		options,
		{ args: [groupId], body: JSON.stringify(previewInput) },
	);
export const listSharingGrants = (options?: Options) =>
	request<listSharingGrantsResponseSuccess>("listSharingGrants", options);
export const grantSharedTransaction = (
	grantRequest: NonReadonly<GrantRequest>,
	options?: Options,
) =>
	request<grantSharedTransactionResponseSuccess>(
		"grantSharedTransaction",
		options,
		{ body: JSON.stringify(grantRequest) },
	);
export const revokeSharedTransaction = (
	grantRequest: NonReadonly<GrantRequest>,
	options?: Options,
) =>
	request<revokeSharedTransactionResponseSuccess>(
		"revokeSharedTransaction",
		options,
		{ body: JSON.stringify(grantRequest) },
	);
export const excludeSharedTransaction = (
	grantRequest: NonReadonly<GrantRequest>,
	options?: Options,
) =>
	request<excludeSharedTransactionResponseSuccess>(
		"excludeSharedTransaction",
		options,
		{ body: JSON.stringify(grantRequest) },
	);
export const removeSharedExclusion = (
	grantRequest: NonReadonly<GrantRequest>,
	options?: Options,
) =>
	request<removeSharedExclusionResponseSuccess>(
		"removeSharedExclusion",
		options,
		{ body: JSON.stringify(grantRequest) },
	);
export const listInbox = (options?: Options) =>
	request<listInboxResponseSuccess>("listInbox", options);
export const acceptInboxShare = (
	inboxMutation: NonReadonly<InboxMutation>,
	options?: Options,
) =>
	request<acceptInboxShareResponseSuccess>("acceptInboxShare", options, {
		body: JSON.stringify(inboxMutation),
	});
export const declineInboxShare = (
	inboxMutation: NonReadonly<InboxMutation>,
	options?: Options,
) =>
	request<declineInboxShareResponseSuccess>("declineInboxShare", options, {
		body: JSON.stringify(inboxMutation),
	});
export const dismissInboxShare = (
	inboxMutation: NonReadonly<InboxMutation>,
	options?: Options,
) =>
	request<dismissInboxShareResponseSuccess>("dismissInboxShare", options, {
		body: JSON.stringify(inboxMutation),
	});
export const markInboxShareRead = (
	inboxMutation: NonReadonly<InboxMutation>,
	options?: Options,
) =>
	request<markInboxShareReadResponseSuccess>("markInboxShareRead", options, {
		body: JSON.stringify(inboxMutation),
	});
export const deviceStart = (options?: Options) =>
	request<deviceStartResponseSuccess>("deviceStart", options);
export const devicePoll = (
	devicePoll: NonReadonly<DevicePoll>,
	options?: Options,
) =>
	request<devicePollResponseSuccess>("devicePoll", options, {
		body: JSON.stringify(devicePoll),
	});
export const deviceRefresh = (
	deviceRefresh: NonReadonly<DeviceRefresh>,
	options?: Options,
) =>
	request<deviceRefreshResponseSuccess>("deviceRefresh", options, {
		body: JSON.stringify(deviceRefresh),
	});
