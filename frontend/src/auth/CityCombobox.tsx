import { useId, useRef, useState } from "react";
import { X } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { cn } from "@/lib/utils.ts";
import type { ProfileCity } from "@/api/contracts.ts";
import type { Session } from "./sessionContext.ts";
import { useCitySearch } from "@/state/useFinancialProfile.ts";

/** "Name, Region, Country"; an empty region is omitted. */
export function formatCity(city: ProfileCity): string {
	return [city.name, city.region, city.country].filter(Boolean).join(", ");
}

/**
 * Searchable city combobox: typing filters through the debounced city search,
 * ArrowUp/ArrowDown move the active option, Enter selects it, the first
 * Escape closes only the list (a second Escape can dismiss an outer
 * dismissible layer), and the clear button removes text and selection together.
 */
export function CityCombobox({
	id,
	text,
	selected,
	disabled = false,
	session,
	onTextChange,
	onSelect,
}: {
	id: string;
	text: string;
	selected: ProfileCity | null;
	disabled?: boolean;
	session?: Session | null;
	onTextChange: (text: string) => void;
	onSelect: (city: ProfileCity | null) => void;
}) {
	const listboxId = useId();
	const inputRef = useRef<HTMLInputElement>(null);
	const [open, setOpen] = useState(false);
	const [activeIndex, setActiveIndex] = useState(0);
	const search = useCitySearch(text, session);
	const cities = search.cities;
	// The first suggestion is active by default; clamp the stored index to
	// the current result set instead of resetting it in an effect.
	const effectiveActiveIndex =
		cities.length === 0
			? -1
			: Math.min(Math.max(activeIndex, 0), cities.length - 1);

	const showList =
		open &&
		!disabled &&
		text.trim().length >= 2 &&
		(search.isFetching ||
			cities.length > 0 ||
			search.query.isSuccess ||
			search.isError);
	const optionId = (index: number) => `${listboxId}-option-${index}`;

	function selectCity(city: ProfileCity) {
		onSelect(city);
		onTextChange(formatCity(city));
		setOpen(false);
		setActiveIndex(0);
	}

	function clearCity() {
		onSelect(null);
		onTextChange("");
		setOpen(false);
		setActiveIndex(0);
		inputRef.current?.focus();
	}

	return (
		<div className="relative">
			<Input
				ref={inputRef}
				id={id}
				type="text"
				role="combobox"
				aria-expanded={showList}
				aria-controls={listboxId}
				aria-activedescendant={
					showList && effectiveActiveIndex >= 0
						? optionId(effectiveActiveIndex)
						: undefined
				}
				aria-autocomplete="list"
				autoComplete="off"
				placeholder="Search your current city"
				disabled={disabled}
				value={text}
				className="pr-9"
				onFocus={() => setOpen(true)}
				onChange={(event) => {
					const value = event.target.value;
					onTextChange(value);
					if (selected && value !== formatCity(selected)) onSelect(null);
					setOpen(true);
					// A new text means new results: Enter must pick their first
					// suggestion, not the option active for the previous text.
					setActiveIndex(0);
				}}
				onKeyDown={(event) => {
					if (event.key === "ArrowDown") {
						event.preventDefault();
						setOpen(true);
						setActiveIndex(
							effectiveActiveIndex < 0
								? 0
								: Math.min(effectiveActiveIndex + 1, cities.length - 1),
						);
					} else if (event.key === "ArrowUp") {
						event.preventDefault();
						setActiveIndex(
							effectiveActiveIndex <= 0 ? 0 : effectiveActiveIndex - 1,
						);
					} else if (event.key === "Enter") {
						if (
							showList &&
							effectiveActiveIndex >= 0 &&
							cities[effectiveActiveIndex]
						) {
							event.preventDefault();
							selectCity(cities[effectiveActiveIndex]);
						}
					} else if (event.key === "Escape" && showList) {
						// Close only the list. stopPropagation keeps this Escape
						// from also dismissing an outer dismissible layer; a second
						// Escape, with the list closed, bubbles through to it.
						event.stopPropagation();
						setOpen(false);
					}
				}}
				onBlur={(event) => {
					if (!event.currentTarget.parentElement?.contains(event.relatedTarget))
						setOpen(false);
				}}
			/>
			{text !== "" && !disabled && (
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					aria-label="Clear city"
					className="absolute top-1/2 right-1 -translate-y-1/2"
					onClick={clearCity}
				>
					<X size={14} aria-hidden="true" />
				</Button>
			)}
			<p role="status" className="sr-only">
				{showList && search.query.isSuccess
					? `${cities.length} city suggestion${cities.length === 1 ? "" : "s"} available`
					: ""}
			</p>
			{showList && (
				<div className="absolute inset-x-0 top-full z-(--z-menu) mt-1 max-h-72 overflow-y-auto rounded-xl bg-popover p-1 text-popover-foreground shadow-md ring-1 ring-foreground/10">
					{cities.length > 0 ? (
						<ul
							id={listboxId}
							// oxlint-disable-next-line jsx-a11y/no-noninteractive-element-to-interactive-role -- the combobox input owns keyboard interaction for the listbox.
							role="listbox"
							aria-label="City suggestions"
							className="m-0 grid list-none gap-0.5 p-0"
						>
							{cities.map((city, index) => (
								<li
									key={city.geonameId}
									id={optionId(index)}
									// oxlint-disable-next-line jsx-a11y/no-noninteractive-element-to-interactive-role -- listbox options are activated through the combobox input, per the ARIA combobox pattern.
									role="option"
									aria-selected={index === effectiveActiveIndex}
									className={cn(
										"cursor-pointer rounded-lg px-2.5 py-1.5 text-sm",
										index === effectiveActiveIndex &&
											"bg-accent text-accent-foreground",
									)}
									onMouseDown={(event) => event.preventDefault()}
									onMouseEnter={() => setActiveIndex(index)}
									onClick={() => selectCity(city)}
								>
									{formatCity(city)}
								</li>
							))}
						</ul>
					) : search.isError ? (
						<p
							role="alert"
							className="m-0 px-2.5 py-1.5 text-sm text-destructive"
						>
							City search could not be loaded.
						</p>
					) : search.isFetching ? (
						<p
							role="status"
							className="m-0 px-2.5 py-1.5 text-sm text-muted-foreground"
						>
							Searching cities…
						</p>
					) : (
						<p className="m-0 px-2.5 py-1.5 text-sm text-muted-foreground">
							No cities found.
						</p>
					)}
				</div>
			)}
		</div>
	);
}
