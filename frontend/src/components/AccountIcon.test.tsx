import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { AccountIcon, AccountLabel } from "./AccountIcon.tsx";

const base = {
	id: "checking",
	kind: "cash" as const,
	color: null,
};

function classTokens(element: HTMLElement) {
	return element.className.split(/\s+/).filter(Boolean);
}

function wrapperOf(container: HTMLElement) {
	return container.firstElementChild as HTMLElement;
}

/** Default-size cash badge chrome from accountIconStyles (no sizing). */
const accountBadgeClasses = [
	"rounded-md",
	"border",
	"border-transparent",
	"bg-accent",
];

/** The wrapper's one box: the size utility plus its carried px value. */
const boxClass = "size-(--business-logo-size)";

function expectFixedBox(wrapper: HTMLElement, px: string) {
	expect(wrapper.style.getPropertyValue("--business-logo-size")).toBe(px);
	expect(classTokens(wrapper)).toContain(boxClass);
}

describe("AccountIcon", () => {
	it("keeps the generic glyph without a logo key", () => {
		const { container } = render(<AccountIcon account={base} />);
		expect(container.querySelector("img")).toBeNull();
		const wrapper = wrapperOf(container);
		const tokens = classTokens(wrapper);
		for (const badgeClass of accountBadgeClasses) {
			expect(tokens).toContain(badgeClass);
		}
		// The fallback glyph scales from the box inside BusinessLogo.
		expect(tokens).toContain("[&>svg]:size-[55%]");
		expectFixedBox(wrapper, "36px");

		const small = render(<AccountIcon account={base} size="sm" />);
		expectFixedBox(wrapperOf(small.container), "32px");
	});

	it("keeps savings and kind behavior with a logo key present", () => {
		const { container } = render(
			<AccountIcon
				account={{ ...base, id: "savings", recognizedBusinessKey: "chase" }}
			/>,
		);
		expect(container.querySelector("svg.lucide-piggy-bank")).not.toBeNull();
		expect(container.querySelector("img")?.getAttribute("src")).toBe(
			"/v1/assets/business-logos/chase",
		);
		const colored = render(
			<AccountIcon account={{ ...base, color: "#4287f5" }} size="lg" />,
		);
		const coloredWrapper = colored.container.firstElementChild as HTMLElement;
		// The lg variant's one box value replaces the old glyph-size map.
		expectFixedBox(coloredWrapper, "48px");
		expect(coloredWrapper.style.getPropertyValue("--account-color")).toBe(
			"#4287f5",
		);
	});

	it("shows the generic glyph while the logo loads, then only the bare logo", () => {
		const { container } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "paypal" }} />,
		);
		const image = container.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("alt")).toBe("");
		expect(image.getAttribute("aria-hidden")).toBe("true");
		// Contained in the wrapper box, never sized by height alone.
		expect(image.style.height).toBe("");
		expect(image.style.width).toBe("");
		for (const containedClass of [
			"h-auto",
			"w-auto",
			"max-h-full",
			"max-w-full",
			"object-contain",
		]) {
			expect(image.className).toContain(containedClass);
		}
		expect(image.className).toContain("opacity-0");
		expect(image.className).toContain("dark:invert");
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		const loadingWrapper = wrapperOf(container);
		const loadingTokens = classTokens(loadingWrapper);
		for (const badgeClass of accountBadgeClasses) {
			expect(loadingTokens).toContain(badgeClass);
		}
		expectFixedBox(loadingWrapper, "36px");

		fireEvent.load(image);
		expect(container.querySelector("svg")).toBeNull();
		expect(container.querySelector("img")?.className).not.toContain(
			"opacity-0",
		);
		expect(container.querySelector("img")?.className).toContain("dark:invert");
		const loadedWrapper = wrapperOf(container);
		const loadedTokens = classTokens(loadedWrapper);
		for (const badgeClass of accountBadgeClasses) {
			expect(loadedTokens).not.toContain(badgeClass);
		}
		expect(loadedTokens).toContain("grid");
		expect(loadedTokens).toContain("shrink-0");
		expect(loadedTokens).toContain("place-items-center");
		// Same single box once loaded: no growth with the mark's aspect.
		expectFixedBox(loadedWrapper, "36px");
	});

	it("shows only the bare logo after it loads for a keyed account", () => {
		const { container } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "chase" }} />,
		);
		fireEvent.load(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg")).toBeNull();
		expect(container.querySelector("img")?.className).not.toContain(
			"opacity-0",
		);
		const loadedTokens = classTokens(wrapperOf(container));
		for (const badgeClass of accountBadgeClasses) {
			expect(loadedTokens).not.toContain(badgeClass);
		}
		expectFixedBox(wrapperOf(container), "36px");
	});

	it("falls back on asset failure and resets when the key changes", () => {
		const { container, rerender } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "venmo" }} />,
		);
		fireEvent.error(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("img")).toBeNull();
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		const failedTokens = classTokens(wrapperOf(container));
		for (const badgeClass of accountBadgeClasses) {
			expect(failedTokens).toContain(badgeClass);
		}
		expectFixedBox(wrapperOf(container), "36px");

		rerender(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "klarna" }} />,
		);
		const next = container.querySelector("img") as HTMLImageElement;
		expect(next.getAttribute("src")).toBe("/v1/assets/business-logos/klarna");
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		expect(classTokens(wrapperOf(container))).toContain("bg-accent");
		fireEvent.load(next);
		expect(container.querySelector("svg")).toBeNull();
		expect(classTokens(wrapperOf(container))).not.toContain("bg-accent");
	});

	it("keeps caller classes in every state while the badge wraps only the fallback", () => {
		const { container, rerender } = render(
			<AccountIcon
				account={{ ...base, recognizedBusinessKey: "paypal" }}
				className="size-6"
			/>,
		);
		// Loading: the fallback badge shows around the caller's own box.
		// size-6 merges after the box class and replaces it, in every state,
		// while badge chrome stays fallback-only.
		let tokens = classTokens(wrapperOf(container));
		expect(tokens).toContain("size-6");
		expect(tokens).not.toContain(boxClass);
		expect(tokens).toContain("bg-accent");

		fireEvent.error(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		tokens = classTokens(wrapperOf(container));
		expect(tokens).toContain("size-6");
		expect(tokens).not.toContain(boxClass);
		expect(tokens).toContain("bg-accent");

		rerender(
			<AccountIcon
				account={{ ...base, recognizedBusinessKey: "klarna" }}
				className="size-6"
			/>,
		);
		fireEvent.load(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg")).toBeNull();
		tokens = classTokens(wrapperOf(container));
		expect(tokens).toContain("size-6");
		expect(tokens).not.toContain(boxClass);
		expect(tokens).not.toContain("bg-accent");
		expect(tokens).not.toContain("rounded-md");
		expect(tokens).not.toContain("border");
	});

	it("resets a loaded logo when the key changes", () => {
		const { container, rerender } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "chase" }} />,
		);
		fireEvent.load(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg")).toBeNull();
		rerender(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "discover" }} />,
		);
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		expect(classTokens(wrapperOf(container))).toContain("rounded-md");
		expectFixedBox(wrapperOf(container), "36px");
	});

	it("keeps account labels and their name semantics unchanged", () => {
		const { container } = render(
			<AccountLabel
				account={{ ...base, name: "Checking", recognizedBusinessKey: "chase" }}
			/>,
		);
		expect(container.textContent).toContain("Checking");
		expect(container.textContent).toContain("Cash");
		expect(container.querySelector("img")?.getAttribute("src")).toBe(
			"/v1/assets/business-logos/chase",
		);
	});
});
