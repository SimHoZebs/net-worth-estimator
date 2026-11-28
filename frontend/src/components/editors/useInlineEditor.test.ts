import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useInlineEditor } from "./useInlineEditor.ts";

describe("useInlineEditor discard confirmation", () => {
	it("opens for an active field even when the draft is clean", () => {
		const hook = renderHook(() =>
			useInlineEditor({
				key: "account-1",
				source: { name: "Checking" },
				conflictMessage: "Changed elsewhere.",
				onClose: () => {},
			}),
		);
		act(() => hook.result.current.setActiveField("name"));
		expect(hook.result.current.dirty).toBe(false);
		act(() => hook.result.current.setConfirmCancel(true));
		expect(hook.result.current.confirmCancel).toBe(true);
	});

	it("still closes directly when no field is active and the draft is clean", () => {
		const hook = renderHook(() =>
			useInlineEditor({
				key: "account-2",
				source: { name: "Checking" },
				conflictMessage: "Changed elsewhere.",
				onClose: () => {},
			}),
		);
		expect(hook.result.current.requestClose()).toBe(true);
		expect(hook.result.current.confirmCancel).toBe(false);
	});
});
