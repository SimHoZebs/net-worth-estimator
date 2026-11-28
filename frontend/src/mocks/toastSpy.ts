import { vi } from "vitest";
import { toast } from "../components/ui/toast.tsx";

export interface ToastRecord {
	id?: string;
	type?: unknown;
	description?: unknown;
	actionProps?: { children?: unknown; onClick?: unknown };
	onClose?: unknown;
}

/** One toast recorder for every suite that asserts published notices. */
export function setupToastSpy() {
	const published: ToastRecord[] = [];
	const closed: (string | undefined)[] = [];
	vi.spyOn(toast, "add").mockImplementation((options) => {
		published.push(options);
		return options.id ?? "toast-test";
	});
	vi.spyOn(toast, "close").mockImplementation((id) => {
		closed.push(id);
	});
	return { published, closed };
}
