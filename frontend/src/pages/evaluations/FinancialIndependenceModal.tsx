import { TriangleAlert } from "lucide-react";
import {
	Sheet,
	SheetBody,
	SheetContent,
	SheetDescription,
	SheetHeader,
	SheetTitle,
} from "@/components/ui/sheet.tsx";
import {
	Tabs,
	TabsList,
	TabsTrigger,
	TabsContent,
} from "@/components/ui/tabs.tsx";
import {
	type FinancialIndependenceAnalysis,
	type FinancialIndependenceRange,
} from "@/domain/financialIndependence.ts";
import type { EvaluationDisplay } from "@/domain/result.ts";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { DiagnosticList } from "./EvaluationDiagnostics.tsx";
import { IndependenceConfigure } from "./IndependenceConfigure.tsx";
import { IndependenceDataTable } from "./IndependenceDataTable.tsx";
import { IndependenceEvidence } from "./IndependenceEvidence.tsx";
import { IndependenceOverview } from "./IndependenceOverview.tsx";

type FinancialIndependenceItem = EvaluationDisplay & {
	financialIndependence: FinancialIndependenceAnalysis;
};

export function FinancialIndependenceModal({
	item,
	range,
	onClose,
}: {
	item: FinancialIndependenceItem;
	range: FinancialIndependenceRange | null;
	onClose: () => void;
}) {
	const analysis = item.financialIndependence;
	const candidate =
		analysis.candidates.find((row) => row.date === analysis.defaultDate) ??
		analysis.candidates[0];
	return (
		<Sheet
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<SheetContent side="right">
				<SheetHeader>
					<SheetTitle>
						{item.evaluation.name || item.evaluation.instanceId}
					</SheetTitle>
					<SheetDescription className="sr-only">
						Financial independence detail view
					</SheetDescription>
				</SheetHeader>
				<SheetBody className="flex flex-col gap-4">
					<Tabs defaultValue="overview">
						<TabsList
							variant="line"
							scrollable
							aria-label="Financial independence detail view"
							activateOnFocus
							className="mb-6 gap-6 max-sm:gap-5"
						>
							<TabsTrigger value="overview" className="flex-none">
								Overview
							</TabsTrigger>
							<TabsTrigger value="configure" className="flex-none">
								Configure
							</TabsTrigger>
						</TabsList>
						<TabsContent value="overview">
							<div className="grid content-start gap-6">
								<IndependenceOverview
									analysis={analysis}
									range={range}
									candidate={candidate}
								/>
								{candidate && (
									<IndependenceEvidence
										candidate={candidate}
										analysis={analysis}
									/>
								)}
								<IndependenceDataTable analysis={analysis} />
							</div>
						</TabsContent>
						<TabsContent value="configure">
							<div className="grid content-start gap-3">
								<p className="m-0 text-xs text-muted-foreground">
									Saving recalculates the projection.
								</p>
								<IndependenceConfigure
									instanceId={item.evaluation.instanceId}
								/>
							</div>
						</TabsContent>
					</Tabs>
					{!!analysis.diagnostics.length && (
						<details open>
							<summary className="cursor-pointer text-xs font-semibold text-warning-text">
								<TriangleAlert
									size={14}
									className="mr-1 inline"
									aria-hidden="true"
								/>
								{analysis.diagnostics.length} source or configuration{" "}
								{analysis.diagnostics.length === 1 ? "issue" : "issues"}
							</summary>
							<Alert variant="warning" className="mt-2">
								<AlertDescription>
									<DiagnosticList
										diagnostics={analysis.diagnostics}
										accountNames={analysis.accountNames}
										messageFor={(diagnostic) =>
											diagnostic.code ===
											"missing-financial-independence-source"
												? "A selected funding source is unavailable and was excluded."
												: diagnostic.message
										}
									/>
								</AlertDescription>
							</Alert>
						</details>
					)}
				</SheetBody>
			</SheetContent>
		</Sheet>
	);
}
