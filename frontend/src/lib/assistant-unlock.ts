/** The module entry shape returned by `GET /tenants/{id}/modules`, narrowed to what unlock needs. */
export type AssistantModuleState = {
	id: string;
	unlock: boolean;
	access: { enabled: boolean };
};

/**
 * Whether to offer "Unlock AI" for the workspace: the install can unlock by email (self-hosted, configured,
 * assistant installed), the assistant is not yet unlocked, and AI is on for the workspace. Onboarding reuses
 * this so both surfaces agree.
 */
export function shouldShowAssistantUnlock(module: AssistantModuleState | undefined, aiOn: boolean): boolean {
	return !!module && module.unlock && !module.access.enabled && aiOn;
}
