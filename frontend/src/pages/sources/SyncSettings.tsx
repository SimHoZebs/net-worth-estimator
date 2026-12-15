import { GmailProviderPanel } from "./GmailProviderPanel.tsx";
import { SyncProviderPanel } from "./SyncProviderPanel.tsx";

// Both provider sections render directly. Each panel fetches its own
// credential endpoint (and server status where it needs it), so no
// provider listing gates or orders this page.
export function SyncSettings() {
	return (
		<section aria-label="Bank sync">
			<div className="grid gap-6">
				<section aria-label="SimpleFIN">
					<SyncProviderPanel />
				</section>
				<section aria-label="Gmail">
					<GmailProviderPanel />
				</section>
			</div>
		</section>
	);
}
