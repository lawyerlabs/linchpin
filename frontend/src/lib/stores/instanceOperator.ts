import { writable } from 'svelte/store';
import { api } from '#lib/api.ts';
import { authStore } from '#lib/stores/auth.ts';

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

// A new sign-in gets a new refresh token (access-token refresh keeps it), so a session switch
// without a sign-out still drops the previous person's flag and any in-flight answer.
let session: string | null = null;
authStore.subscribe(({ refreshToken }) => {
	if (refreshToken === session) return;
	session = refreshToken;
	resetInstanceOperator();
	if (refreshToken) void loadInstanceOperator();
});
