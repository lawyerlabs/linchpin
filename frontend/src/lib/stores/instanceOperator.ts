import { writable } from 'svelte/store';
import { api } from '#lib/api.ts';

/** Whether the signed-in person may use instance-wide administration. */
export const instanceOperator = writable(false);
let request: Promise<void> | null = null;
let generation = 0;

/** Loads once per sign-in. Errors fail closed. */
export function loadInstanceOperator(): Promise<void> {
	if (!request) {
		const currentGeneration = generation;
		request = api.getCurrentUser().then(
			(user) => { if (generation === currentGeneration) instanceOperator.set(user.is_instance_operator === true); },
			() => { if (generation === currentGeneration) instanceOperator.set(false); }
		);
	}
	return request;
}

export function resetInstanceOperator(): void {
	generation++;
	request = null;
	instanceOperator.set(false);
}
