import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { Card, CardContent } from "@/components/ui/card.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import { useIntegrations } from "../../state/integrations.ts";
import { IntegrationsList } from "./IntegrationsList.tsx";

export function SyncSettings() {
	const providers = useIntegrations();

	if (providers.isPending || providers.isError) {
		return (
			<Card aria-label="Bank sync">
				<CardContent>
					{providers.isPending ? (
						<Skeleton
							className="h-10 w-full"
							label="Loading sync connection…"
						/>
					) : (
						<RetryAlert
							icon
							message="The sync connection could not be loaded."
							onRetry={() => void providers.refetch()}
						/>
					)}
				</CardContent>
			</Card>
		);
	}

	return (
		<section aria-label="Bank sync">
			<IntegrationsList providers={providers.data ?? []} />
		</section>
	);
}
