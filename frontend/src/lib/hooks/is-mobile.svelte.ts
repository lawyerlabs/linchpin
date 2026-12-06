import { MediaQuery } from "svelte/reactivity";

// LegalX: the app shell switches to the mobile drawer at 1024px and below (legacy layout breakpoint).
const DEFAULT_MOBILE_BREAKPOINT = 1025;

export class IsMobile extends MediaQuery {
	constructor(breakpoint: number = DEFAULT_MOBILE_BREAKPOINT) {
		super(`max-width: ${breakpoint - 1}px`);
	}
}
