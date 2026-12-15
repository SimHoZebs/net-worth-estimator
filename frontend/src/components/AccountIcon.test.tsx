import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { AccountIcon, AccountLabel } from "./AccountIcon.tsx";

const base = {
	id: "checking",
	kind: "cash" as const,
	color: null,
};

function wrapperOf(container: HTMLElement) {
	return container.firstElementChild as HTMLElement;
}

// JSDOM applies no CSS, so the only box contract observable here is the
// px value the wrapper carries. The rendered square box and the contained
// logo inside it are covered by the Playwright business-logo spec.
function expectFixedBox(wrapper: HTMLElement, px: string) {
	expect(wrapper.style.getPropertyValue("--business-logo-size")).toBe(px);
}

describe("AccountIcon", () => {
	it("keeps the generic glyph without a logo key", () => {
		const { container } = render(<AccountIcon account={base} />);
		expect(container.querySelector("img")).toBeNull();
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		expectFixedBox(wrapperOf(container), "36px");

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
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		expectFixedBox(wrapperOf(container), "36px");

		fireEvent.load(image);
		expect(container.querySelector("svg")).toBeNull();
		expect(container.querySelector("img")).not.toBeNull();
		// Same single box once loaded: no growth with the mark's aspect.
		expectFixedBox(wrapperOf(container), "36px");
	});

	it("shows only the bare logo after it loads for a keyed account", () => {
		const { container } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "chase" }} />,
		);
		fireEvent.load(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg")).toBeNull();
		expectFixedBox(wrapperOf(container), "36px");
	});

	it("falls back on asset failure and resets when the key changes", () => {
		const { container, rerender } = render(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "venmo" }} />,
		);
		fireEvent.error(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("img")).toBeNull();
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		expectFixedBox(wrapperOf(container), "36px");

		rerender(
			<AccountIcon account={{ ...base, recognizedBusinessKey: "klarna" }} />,
		);
		const next = container.querySelector("img") as HTMLImageElement;
		expect(next.getAttribute("src")).toBe("/v1/assets/business-logos/klarna");
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();
		fireEvent.load(next);
		expect(container.querySelector("svg")).toBeNull();
	});

	it("keeps the fallback and loaded states with caller sizing present", () => {
		const { container, rerender } = render(
			<AccountIcon
				account={{ ...base, recognizedBusinessKey: "paypal" }}
				className="size-6"
			/>,
		);
		// A caller-supplied box must not break the loading, failed, or
		// loaded states; which box wins is a rendered-layout question the
		// Playwright spec covers, not a class-string question.
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();

		fireEvent.error(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg.lucide-wallet")).not.toBeNull();

		rerender(
			<AccountIcon
				account={{ ...base, recognizedBusinessKey: "klarna" }}
				className="size-6"
			/>,
		);
		fireEvent.load(container.querySelector("img") as HTMLImageElement);
		expect(container.querySelector("svg")).toBeNull();
		expect(container.querySelector("img")).not.toBeNull();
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
