import { Component, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button.tsx";

// A render throw in a page swaps only the page body. The workspace layout
// around this boundary (sidebar, topbar, heading) stays mounted, so the
// user can navigate away instead of reloading. A pathname change is a new
// page, so it clears the caught error; Try again retries the same page.
export class OutletErrorBoundary extends Component<
	{ children: ReactNode; resetKey: string },
	{ error: Error | null; resetKey: string }
> {
	constructor(props: { children: ReactNode; resetKey: string }) {
		super(props);
		this.state = { error: null, resetKey: props.resetKey };
	}

	static getDerivedStateFromProps(
		props: { resetKey: string },
		state: { error: Error | null; resetKey: string },
	) {
		if (state.error && state.resetKey !== props.resetKey) {
			return { error: null, resetKey: props.resetKey };
		}
		return { resetKey: props.resetKey };
	}

	static getDerivedStateFromError(error: Error) {
		return { error };
	}

	override render() {
		if (!this.state.error) return this.props.children;
		return (
			<section
				aria-label="Page unavailable"
				className="grid justify-items-start gap-4 p-6"
			>
				<h2 className="text-2xl">Something went wrong</h2>
				<p>
					This page could not be displayed. Your other pages are still available
					from navigation.
				</p>
				<div className="flex flex-wrap items-center gap-3">
					<Link to="/outlook" className="text-primary underline">
						Go to Outlook
					</Link>
					<Button
						variant="secondary"
						onClick={() => this.setState({ error: null })}
					>
						Try again
					</Button>
				</div>
			</section>
		);
	}
}
