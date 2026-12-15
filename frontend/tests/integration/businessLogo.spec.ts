import { expect, test, type Page } from "./base.ts";
import { resetFixture } from "./fixture.ts";

// The unit logo suites run in JSDOM, which applies no CSS: they keep the
// src/alt/glyph-swap contracts and the carried box size, but containment
// and dark-mode rendering can only be measured in a real browser. This
// spec seeds a recognized Spotify bank transaction and checks the loaded
// logo's rendered geometry inside its fixed transaction-row box.
test.use({
	fixtureOptions: {
		bankTransactions: [
			{
				id: "logo-layout-spotify",
				description: "Spotify",
				amount: "-12.00",
				posted: Math.floor(Date.now() / 1000),
			},
		],
	},
});

async function expectLoadedLogoFitsBox(page: Page, mode: "light" | "dark") {
	await page.addInitScript((theme) => {
		window.localStorage.setItem("waypoint-theme", theme);
	}, mode);
	await page.goto("/transactions");
	await expect(
		page.getByRole("button", { name: /^View Spotify/ }),
	).toBeVisible();
	const logo = page.locator(
		'[data-transaction-icon] img[src*="/v1/assets/business-logos/spotify"]',
	);
	await expect(logo).toBeVisible();
	await expect
		.poll(() =>
			logo.evaluate(
				(img) =>
					(img as HTMLImageElement).complete &&
					(img as HTMLImageElement).naturalWidth > 0,
			),
		)
		.toBe(true);
	await logo.scrollIntoViewIfNeeded();
	const geometry = await logo.evaluate((img) => {
		const wrapper = img.closest("[data-transaction-icon]");
		if (!wrapper)
			throw new Error("loaded logo has no transaction-icon wrapper");
		const imageRect = img.getBoundingClientRect();
		const boxRect = wrapper.getBoundingClientRect();
		const style = getComputedStyle(img);
		return {
			dark: document.documentElement.classList.contains("dark"),
			naturalWidth: (img as HTMLImageElement).naturalWidth,
			backgroundColor: style.backgroundColor,
			opacity: style.opacity,
			image: {
				x: imageRect.x,
				y: imageRect.y,
				right: imageRect.right,
				bottom: imageRect.bottom,
				width: imageRect.width,
				height: imageRect.height,
			},
			box: {
				x: boxRect.x,
				y: boxRect.y,
				right: boxRect.right,
				bottom: boxRect.bottom,
				width: boxRect.width,
				height: boxRect.height,
			},
		};
	});
	expect(geometry.dark).toBe(mode === "dark");
	expect(geometry.naturalWidth).toBeGreaterThan(0);
	// Loaded, not the loading state's hidden mark.
	expect(geometry.opacity).toBe("1");
	// The one fixed transaction-row box, square at its declared size.
	expect(
		Math.abs(geometry.box.width - geometry.box.height),
	).toBeLessThanOrEqual(1);
	expect(Math.abs(geometry.box.width - 32)).toBeLessThanOrEqual(1);
	// The loaded logo is contained in that box, never growing past it.
	expect(geometry.image.width).toBeGreaterThan(0);
	expect(geometry.image.height).toBeGreaterThan(0);
	expect(geometry.image.width).toBeLessThanOrEqual(geometry.box.width + 1);
	expect(geometry.image.height).toBeLessThanOrEqual(geometry.box.height + 1);
	expect(geometry.image.x).toBeGreaterThanOrEqual(geometry.box.x - 1);
	expect(geometry.image.y).toBeGreaterThanOrEqual(geometry.box.y - 1);
	expect(geometry.image.right).toBeLessThanOrEqual(geometry.box.right + 1);
	expect(geometry.image.bottom).toBeLessThanOrEqual(geometry.box.bottom + 1);
	// Transaction logos sit on a light backing in dark mode so the mark
	// itself stays its authored colors; in light mode there is no backing.
	expect(geometry.backgroundColor).toBe(
		mode === "dark" ? "rgb(255, 255, 255)" : "rgba(0, 0, 0, 0)",
	);
}

// AccountIcon takes the other dark-mode branch: on a plain surface the
// loaded mark is inverted instead of kept on a light backing. The synced
// Chase institution makes the checking account a recognized Chase logo on
// its detail page, where AccountIcon renders at the large size.
async function expectAccountLogoInvertedInDark(page: Page) {
	await resetFixture({
		syncLink: {
			bridgeAccountId: "sf.logo.checking",
			modelAccountId: "checking",
			bridgeName: "Chase checking",
			institution: "Chase",
			currency: "USD",
		},
	});
	await page.addInitScript((theme) => {
		window.localStorage.setItem("waypoint-theme", theme);
	}, "dark");
	await page.goto("/accounts/checking");
	const logo = page.locator('img[src*="/v1/assets/business-logos/chase"]');
	await expect(logo).toBeVisible();
	await expect
		.poll(() =>
			logo.evaluate(
				(img) =>
					(img as HTMLImageElement).complete &&
					(img as HTMLImageElement).naturalWidth > 0,
			),
		)
		.toBe(true);
	await logo.scrollIntoViewIfNeeded();
	const geometry = await logo.evaluate((img) => {
		const wrapper = img.parentElement;
		if (!wrapper) throw new Error("loaded account logo has no wrapper");
		const imageRect = img.getBoundingClientRect();
		const boxRect = wrapper.getBoundingClientRect();
		const style = getComputedStyle(img);
		return {
			dark: document.documentElement.classList.contains("dark"),
			naturalWidth: (img as HTMLImageElement).naturalWidth,
			filter: style.filter,
			opacity: style.opacity,
			image: {
				x: imageRect.x,
				y: imageRect.y,
				right: imageRect.right,
				bottom: imageRect.bottom,
				width: imageRect.width,
				height: imageRect.height,
			},
			box: {
				x: boxRect.x,
				y: boxRect.y,
				right: boxRect.right,
				bottom: boxRect.bottom,
				width: boxRect.width,
				height: boxRect.height,
			},
		};
	});
	expect(geometry.dark).toBe(true);
	expect(geometry.naturalWidth).toBeGreaterThan(0);
	expect(geometry.opacity).toBe("1");
	expect(geometry.filter).toContain("invert(1)");
	// The large AccountIcon box, square at its declared size, containing
	// the loaded logo.
	expect(
		Math.abs(geometry.box.width - geometry.box.height),
	).toBeLessThanOrEqual(1);
	expect(Math.abs(geometry.box.width - 48)).toBeLessThanOrEqual(1);
	expect(geometry.image.width).toBeGreaterThan(0);
	expect(geometry.image.height).toBeGreaterThan(0);
	expect(geometry.image.width).toBeLessThanOrEqual(geometry.box.width + 1);
	expect(geometry.image.height).toBeLessThanOrEqual(geometry.box.height + 1);
	expect(geometry.image.x).toBeGreaterThanOrEqual(geometry.box.x - 1);
	expect(geometry.image.y).toBeGreaterThanOrEqual(geometry.box.y - 1);
	expect(geometry.image.right).toBeLessThanOrEqual(geometry.box.right + 1);
	expect(geometry.image.bottom).toBeLessThanOrEqual(geometry.box.bottom + 1);
}

test("loaded business logo fits its fixed box in light mode", async ({
	page,
}) => {
	await expectLoadedLogoFitsBox(page, "light");
});

test("loaded business logo fits its fixed box in dark mode", async ({
	page,
}) => {
	await expectLoadedLogoFitsBox(page, "dark");
});

test("loaded account logo is inverted and contained in dark mode", async ({
	page,
}) => {
	await expectAccountLogoInvertedInDark(page);
});
