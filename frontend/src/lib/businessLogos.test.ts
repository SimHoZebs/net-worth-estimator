import { describe, expect, it } from "vitest";
import { businessLogoURL } from "./businessLogos.ts";

describe("business logo URL resolver", () => {
	it("never turns metadata into a remote URL or object key", () => {
		const url = businessLogoURL("https://example.com/receipt/secret") as string;
		expect(url.startsWith("/v1/assets/business-logos/")).toBe(true);
		expect(url).not.toContain("//example.com");
		expect(url).not.toContain("/receipt/");
	});
});
