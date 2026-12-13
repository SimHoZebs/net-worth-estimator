import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it } from "vitest";
import {
	ServerQueryWrapper,
	setupQueryScope,
	teardownQueryScope,
} from "../../mocks/testScope.tsx";
import { stubTestServer } from "../../mocks/waypointServer.ts";
import { SharedFeed } from "./SharedFeed.tsx";

beforeEach(() => {
	setupQueryScope();
});

afterEach(() => {
	teardownQueryScope();
});

function seedFeed(server: ReturnType<typeof stubTestServer>) {
	server.setGroups([
		{ id: "g1", name: "Club", role: "member", memberCount: 2, createdAt: 1 },
	]);
	server.setGroupMembers("g1", [
		{
			accountId: "user:alice",
			role: "owner",
			displayName: "alice",
			joinedAt: 1,
		},
	]);
	server.setSharedFeed("g1", {
		groupId: "g1",
		items: [],
		totals: { count: 0, totalAmount: 0, varyingCount: 0, pendingCount: 0 },
		page: { nextCursor: "", hasMore: false },
	});
}

it("renders shared card totals including Unavailable, without transaction content", async () => {
	const server = stubTestServer();
	seedFeed(server);
	server.setSharedCardTotals([
		{
			ownerUserId: "user:alice",
			sourceDisplayName: "alice",
			groupId: "g1",
			accountId: "visa",
			accountName: "Visa Card",
			total: 80,
			unavailable: false,
			periodStart: "2026-12-01",
			through: "2026-12-13",
		},
		{
			ownerUserId: "user:alice",
			sourceDisplayName: "alice",
			groupId: "g1",
			accountId: "amex",
			accountName: "Amex Card",
			total: null,
			unavailable: true,
			periodStart: "2026-12-01",
			through: "2026-12-13",
		},
		{
			ownerUserId: "user:mallory",
			sourceDisplayName: "mallory",
			groupId: "g2",
			accountId: "other",
			accountName: "Other Group Card",
			total: 999,
			unavailable: false,
			periodStart: "2026-12-01",
			through: "2026-12-13",
		},
	]);

	const { container } = render(<SharedFeed groupId="g1" />, {
		wrapper: ServerQueryWrapper,
	});

	expect(await screen.findByText("Card totals")).toBeTruthy();
	expect(screen.getByText("Visa Card")).toBeTruthy();
	expect(screen.getByText(/\$80/)).toBeTruthy();
	expect(screen.getByText("Amex Card")).toBeTruthy();
	expect(screen.getByText("Unavailable")).toBeTruthy();
	expect(
		screen.getAllByText(/Total spent since 2026-12-01 through 2026-12-13/),
	).toHaveLength(2);
	expect(screen.getAllByText(/Shared by alice/)).toHaveLength(2);
	// Another group's total never renders in this group's feed.
	expect(screen.queryByText("Other Group Card")).toBeNull();
	// Nothing transaction-like: no save-a-copy affordance or merchant rows.
	expect(screen.queryByRole("button", { name: /Save a copy/ })).toBeNull();
	expect(container.textContent).not.toContain("Groceries");
});

it("omits the card totals section entirely when nothing is shared", async () => {
	const server = stubTestServer();
	seedFeed(server);
	server.setSharedCardTotals([]);

	render(<SharedFeed groupId="g1" />, { wrapper: ServerQueryWrapper });

	expect(await screen.findByText("No shared transactions")).toBeTruthy();
	expect(screen.queryByLabelText("Card totals")).toBeNull();
	expect(screen.queryByText("Card totals")).toBeNull();
});
