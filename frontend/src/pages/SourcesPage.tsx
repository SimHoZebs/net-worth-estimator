import { useEffect, useState } from "react";
import { AccountPage } from "../auth/AccountPage.tsx";
import {
	Tabs,
	TabsContent,
	TabsList,
	TabsTrigger,
} from "@/components/ui/tabs.tsx";
import { AmountCatalog } from "../components/editors/AmountCatalog.tsx";
import { SyncSettings } from "./sources/SyncSettings.tsx";
import { AnalysisFindings } from "./sources/AnalysisFindings.tsx";

type ConfigTab = "sync" | "amounts" | "analysis" | "account";

const configTabs: Array<{ id: ConfigTab; label: string }> = [
	{ id: "sync", label: "Bank sync" },
	{ id: "amounts", label: "Amounts" },
	{ id: "analysis", label: "Analysis" },
	{ id: "account", label: "Account" },
];

export function SourcesPage() {
	// Tabs own UI state; each panel subscribes to its own queries. A
	// `#about-you` hash (linked from Safe Spending's Configure panel) opens
	// the Account tab at that section.
	const [tab, setTab] = useState<ConfigTab>(() =>
		typeof window !== "undefined" && window.location.hash === "#about-you"
			? "account"
			: "sync",
	);
	useEffect(() => {
		function onHashChange() {
			if (window.location.hash === "#about-you") setTab("account");
		}
		window.addEventListener("hashchange", onHashChange);
		return () => window.removeEventListener("hashchange", onHashChange);
	}, []);
	useEffect(() => {
		if (tab !== "account" || window.location.hash !== "#about-you") return;
		const frame = requestAnimationFrame(() =>
			document.getElementById("about-you")?.scrollIntoView({ block: "start" }),
		);
		return () => cancelAnimationFrame(frame);
	}, [tab]);
	return (
		<Tabs
			value={tab}
			onValueChange={(value) => {
				if (configTabs.some((configTab) => configTab.id === value))
					setTab(value as ConfigTab);
			}}
		>
			<TabsList
				variant="line"
				scrollable
				aria-label="Configuration sections"
				className="mb-6 gap-6"
			>
				{configTabs.map((configTab) => (
					<TabsTrigger
						key={configTab.id}
						value={configTab.id}
						className="flex-none"
					>
						{configTab.label}
					</TabsTrigger>
				))}
			</TabsList>
			<TabsContent value="sync">
				<SyncSettings />
			</TabsContent>
			<TabsContent value="amounts">
				<AmountCatalog />
			</TabsContent>
			<TabsContent value="account">
				<AccountPage />
			</TabsContent>
			<TabsContent value="analysis">
				<AnalysisFindings />
			</TabsContent>
		</Tabs>
	);
}
