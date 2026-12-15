import { Toggle } from "@/components/ui/toggle.tsx";

function TogglePillLabel({ name, detail }: { name: string; detail: string }) {
	return (
		<span className="flex min-w-0 flex-col items-start gap-1">
			<strong>{name}</strong>
			<small className="text-xs text-muted-foreground">{detail}</small>
		</span>
	);
}

export function TogglePill({
	name,
	detail,
	checked,
	disabled = false,
	dirty = false,
	onToggle,
}: {
	name: string;
	detail: string;
	checked: boolean;
	disabled?: boolean;
	dirty?: boolean;
	onToggle: () => void;
}) {
	return (
		<Toggle
			pressed={checked}
			onPressedChange={() => onToggle()}
			disabled={disabled}
			dirty={dirty}
			variant="outline"
			size="lg"
			className="h-auto justify-start px-3 py-2 text-left text-xs"
		>
			<TogglePillLabel name={name} detail={detail} />
		</Toggle>
	);
}
