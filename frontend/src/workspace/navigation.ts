import {
	ArrowRightLeft,
	type Compass,
	Flag,
	Inbox,
	LayoutDashboard,
	Settings,
	ShoppingBag,
	Users,
	Wallet,
	Waves,
} from "lucide-react";

export type Page =
	| "outlook"
	| "accounts"
	| "transactions"
	| "flows"
	| "purchases"
	| "evaluations"
	| "groups"
	| "inbox"
	| "sources";
export type PageDefinition = {
	id: Page;
	label: string;
	icon: typeof Compass;
	title: string;
};

export const pages: PageDefinition[] = [
	{
		id: "outlook",
		label: "Outlook",
		icon: LayoutDashboard,
		title: "Your financial outlook",
	},
	{
		id: "accounts",
		label: "Accounts",
		icon: Wallet,
		title: "Accounts and starting balances",
	},
	{
		id: "transactions",
		label: "Transactions",
		icon: ArrowRightLeft,
		title: "Transactions",
	},
	{
		id: "flows",
		label: "Money flows",
		icon: Waves,
		title: "Where your money moves",
	},
	{
		id: "purchases",
		label: "Planned purchases",
		icon: ShoppingBag,
		title: "Planned purchases",
	},
	{
		id: "evaluations",
		label: "Evaluations",
		icon: Flag,
		title: "Check what your accounts support",
	},
	{
		id: "groups",
		label: "Groups",
		icon: Users,
		title: "Manage your groups",
	},
	{
		id: "inbox",
		label: "Inbox",
		icon: Inbox,
		title: "Transactions shared with you",
	},
	{
		id: "sources",
		label: "Configs",
		icon: Settings,
		title: "How your data is configured",
	},
];

declare module "@tanstack/react-router" {
	interface StaticDataRouteOption {
		page?: Page;
	}
}

/** Typed route path for each page, for Link bindings. */
export const pagePaths = {
	outlook: "/outlook",
	accounts: "/accounts",
	transactions: "/transactions",
	flows: "/flows",
	purchases: "/purchases",
	evaluations: "/evaluations",
	groups: "/groups",
	inbox: "/inbox",
	sources: "/sources",
} as const;

export function pageDefinition(page: Page): PageDefinition {
	return pages.find((item) => item.id === page) ?? pages[0]!;
}

/** Normalize a mount basepath: '' or '/' yields '/', 'app' and '/app/' yield '/app'. */
export function normalizeBasepath(raw?: string | null): string {
	const core = (raw?.trim() ?? "").replace(/^\/+/, "").replace(/\/+$/, "");
	return core === "" ? "/" : `/${core}`;
}

/** Map a pathname mounted under basepath to its router-relative path. */
export function stripBasepath(pathname: string, basepath: string): string {
	const normalized = normalizeBasepath(basepath);
	if (normalized === "/") return pathname;
	if (pathname === normalized) return "/";
	if (pathname.startsWith(`${normalized}/`)) {
		return pathname.slice(normalized.length);
	}
	return pathname;
}
