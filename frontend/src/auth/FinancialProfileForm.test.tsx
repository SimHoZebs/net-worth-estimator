import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FinancialProfileView, ProfileCity } from "@/api/contracts.ts";
import { FinancialProfileForm } from "./FinancialProfileForm.tsx";

const parisFrance: ProfileCity = {
	geonameId: 2988507,
	name: "Paris",
	region: "Île-de-France",
	countryCode: "FR",
	country: "France",
};
const parisTexas: ProfileCity = {
	geonameId: 4717560,
	name: "Paris",
	region: "Texas",
	countryCode: "US",
	country: "United States",
};

const cityState = vi.hoisted(() => ({
	cities: [] as ProfileCity[],
	isFetching: false,
	isError: false,
	searchText: "",
}));

vi.mock("@/state/useFinancialProfile.ts", () => ({
	useCitySearch: (text: string) => {
		cityState.searchText = text;
		return {
			cities: cityState.cities,
			isFetching: cityState.isFetching,
			isError: cityState.isError,
			query: {
				isSuccess: !cityState.isFetching && !cityState.isError,
				isFetching: cityState.isFetching,
				isError: cityState.isError,
			},
		};
	},
	useFinancialProfile: () => {
		throw new Error("The form test does not mount the profile hook.");
	},
}));

afterEach(() => {
	cityState.cities = [];
	cityState.isFetching = false;
	cityState.isError = false;
	cityState.searchText = "";
});

function viewFixture(
	overrides: Partial<FinancialProfileView> = {},
): FinancialProfileView {
	return {
		profile: {
			city: null,
			monthlySavingsGoal: 500,
			statedAnnualIncome: null,
			onboardedAt: null,
		},
		likelyIncome: {
			annualEstimate: 74999.6,
			currency: "USD",
			merchant: "Acme Payroll",
			cadence: "monthly",
		},
		...overrides,
	};
}

describe("FinancialProfileForm", () => {
	it("shows saved values, the likely income line, and the GeoNames attribution", () => {
		render(
			<FinancialProfileForm
				view={viewFixture({
					profile: {
						city: parisFrance,
						monthlySavingsGoal: 500,
						statedAnnualIncome: 60000,
						onboardedAt: null,
					},
				})}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		expect(
			(screen.getByLabelText("Current city") as HTMLInputElement).value,
		).toBe("Paris, Île-de-France, France");
		expect(
			(screen.getByLabelText("Monthly savings goal ($)") as HTMLInputElement)
				.value,
		).toBe("500");
		expect(
			(screen.getByLabelText("Stated annual income ($)") as HTMLInputElement)
				.value,
		).toBe("60000");
		expect(
			screen.getByText(
				/Likely income: about \$75,000 a year from Acme Payroll, monthly/,
			),
		).toBeTruthy();
		const attribution = screen.getByRole("link", {
			name: "GeoNames (CC BY 4.0)",
		});
		expect(attribution.getAttribute("href")).toBe("https://www.geonames.org");
	});

	it("explains unavailable likely income in plain words", () => {
		const { rerender } = render(
			<FinancialProfileForm
				view={viewFixture({ likelyIncome: null })}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		expect(
			screen.getByText("Connect a bank and sync to estimate your income."),
		).toBeTruthy();
		rerender(
			<FinancialProfileForm
				view={viewFixture({
					likelyIncome: null,
					likelyIncomeUnavailable: "mixed-currencies",
				})}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		expect(
			screen.getByText(
				"Income is in several currencies, so it can't be ranked.",
			),
		).toBeTruthy();
	});

	it("searches cities as the user types and selects a suggestion by click", async () => {
		cityState.cities = [parisFrance, parisTexas];
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={onSubmit}
			/>,
		);
		const cityInput = screen.getByLabelText("Current city");
		await user.type(cityInput, "Par");
		expect(cityState.searchText).toBe("Par");
		const option = await screen.findByRole("option", {
			name: "Paris, Île-de-France, France",
		});
		await user.click(option);
		expect((cityInput as HTMLInputElement).value).toBe(
			"Paris, Île-de-France, France",
		);

		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({ city: parisFrance, monthlySavingsGoal: 500 }),
		);
		cityState.cities = [];
	});

	it("selects the active suggestion with arrow keys and Enter", async () => {
		cityState.cities = [parisFrance, parisTexas];
		const user = userEvent.setup();
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		const cityInput = screen.getByLabelText("Current city");
		await user.type(cityInput, "Par");
		await screen.findByRole("option", { name: "Paris, Texas, United States" });
		await user.keyboard("{ArrowDown}{Enter}");
		expect((cityInput as HTMLInputElement).value).toBe(
			"Paris, Texas, United States",
		);
		cityState.cities = [];
	});

	it("shows and announces a failed city search for a fresh query", async () => {
		cityState.isError = true;
		const user = userEvent.setup();
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		await user.type(screen.getByLabelText("Current city"), "Par");
		expect(
			await screen.findByText("City search could not be loaded."),
		).toBeTruthy();
		expect(screen.getAllByRole("alert").length).toBeGreaterThan(0);
	});

	it("resets the active suggestion on new text so Enter picks the first new result", async () => {
		cityState.cities = [parisFrance, parisTexas];
		const user = userEvent.setup();
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={vi.fn(async () => {})}
			/>,
		);
		const cityInput = screen.getByLabelText("Current city");
		await user.type(cityInput, "Par");
		await screen.findByRole("option", { name: "Paris, Texas, United States" });
		await user.keyboard("{ArrowDown}");
		// Typing more text must move activation back to the first suggestion.
		await user.type(cityInput, "i");
		await user.keyboard("{Enter}");
		expect((cityInput as HTMLInputElement).value).toBe(
			"Paris, Île-de-France, France",
		);
	});

	it("clears the city text and selection together", async () => {
		cityState.cities = [parisFrance];
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={onSubmit}
			/>,
		);
		const cityInput = screen.getByLabelText("Current city");
		await user.type(cityInput, "Par");
		await user.click(
			await screen.findByRole("option", {
				name: "Paris, Île-de-France, France",
			}),
		);
		await user.click(screen.getByRole("button", { name: "Clear city" }));
		expect((cityInput as HTMLInputElement).value).toBe("");
		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({ city: null }),
		);
		cityState.cities = [];
	});

	it("copies the rounded likely income into stated income with Use this", async () => {
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={onSubmit}
			/>,
		);
		await user.click(screen.getByRole("button", { name: "Use this" }));
		expect(
			(screen.getByLabelText("Stated annual income ($)") as HTMLInputElement)
				.value,
		).toBe("75000");
		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({ statedAnnualIncome: 75000 }),
		);
	});

	it("rejects an invalid monthly goal, a negative stated income, and unselected city text", async () => {
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={onSubmit}
			/>,
		);
		await user.type(screen.getByLabelText("Current city"), "Par");
		const monthly = screen.getByLabelText("Monthly savings goal ($)");
		await user.clear(monthly);
		await user.type(monthly, "-5");
		await user.type(screen.getByLabelText("Stated annual income ($)"), "-1");
		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).not.toHaveBeenCalled();
		expect(
			screen.getByText("Choose a city from the list, or clear the search."),
		).toBeTruthy();
		expect(
			screen.getByText("Enter a monthly savings goal of $0 or more."),
		).toBeTruthy();
		expect(
			screen.getByText(
				"Enter an annual income of $0 or more, or leave this blank.",
			),
		).toBeTruthy();
	});

	it("sends a blank stated income as not set", async () => {
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		render(
			<FinancialProfileForm
				view={viewFixture({
					profile: {
						city: null,
						monthlySavingsGoal: 250,
						statedAnnualIncome: 40000,
						onboardedAt: "2026-01-01T00:00:00.000Z",
					},
				})}
				submitLabel="Save about you"
				onSubmit={onSubmit}
			/>,
		);
		await user.clear(screen.getByLabelText("Stated annual income ($)"));
		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).toHaveBeenCalledWith(
			expect.objectContaining({ statedAnnualIncome: null }),
		);
	});

	it("keeps sticky-footer actions inside the form so they still submit", async () => {
		const user = userEvent.setup();
		const onSubmit = vi.fn(async () => {});
		const { container } = render(
			<FinancialProfileForm
				view={viewFixture()}
				submitLabel="Save about you"
				onSubmit={onSubmit}
				onSkip={vi.fn(async () => {})}
				actionsPlacement="sticky-footer"
			/>,
		);
		const form = container.querySelector("form");
		const footer = container.querySelector("footer");
		expect(form).not.toBeNull();
		expect(footer).not.toBeNull();
		expect(footer?.closest("form")).toBe(form);
		await user.click(screen.getByRole("button", { name: "Save about you" }));
		expect(onSubmit).toHaveBeenCalledTimes(1);
	});
});
