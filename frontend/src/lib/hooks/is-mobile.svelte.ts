import { MediaQuery } from "svelte/reactivity";

// Mobile below Tailwind's `lg` (1024px); same breakpoint as `max-lg:` and the dock offset in tailwind.css.
const DEFAULT_MOBILE_BREAKPOINT = 1024;

export class IsMobile extends MediaQuery {
	constructor(breakpoint: number = DEFAULT_MOBILE_BREAKPOINT) {
		super(`max-width: ${breakpoint - 1}px`);
	}
}
