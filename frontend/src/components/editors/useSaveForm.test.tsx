import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useSaveForm } from "./useSaveForm.ts";

describe("useSaveForm", () => {
	it("keeps validation failures inline without saving", async () => {
		const save = vi.fn();
		const onSaved = vi.fn();
		const { result } = renderHook(() =>
			useSaveForm({
				validate: () => "Enter a name.",
				save,
				onSaved,
			}),
		);

		await act(async () => result.current.submit());

		expect(result.current.error).toBe("Enter a name.");
		expect(save).not.toHaveBeenCalled();
		expect(onSaved).not.toHaveBeenCalled();
	});

	it("surfaces a save rejection inline and preserves the form for retry", async () => {
		const save = vi.fn().mockResolvedValue({
			ok: false,
			error: "The server rejected the change.",
		});
		const onSaved = vi.fn();
		const onBusy = vi.fn();
		const { result } = renderHook(() =>
			useSaveForm({ validate: () => null, save, onSaved, onBusy }),
		);

		await act(async () => result.current.submit());

		expect(result.current.error).toBe("The server rejected the change.");
		expect(result.current.saving).toBe(false);
		expect(onSaved).not.toHaveBeenCalled();
		expect(onBusy.mock.calls).toEqual([[true], [false]]);
	});

	it("closes only after a confirmed save", async () => {
		const save = vi.fn().mockResolvedValue(true);
		const onSaved = vi.fn();
		const { result } = renderHook(() =>
			useSaveForm({ validate: () => null, save, onSaved }),
		);

		await act(async () => result.current.submit());

		expect(result.current.error).toBeNull();
		expect(onSaved).toHaveBeenCalledOnce();
	});
});
