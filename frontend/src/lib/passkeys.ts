/**
 * Browser side of passkey ceremonies. The server sends WebAuthn options as JSON with base64url
 * binary fields; the browser API wants ArrayBuffers, and the credential it returns must be sent
 * back as JSON. Plain conversion keeps this working in every browser that has WebAuthn.
 */
import * as m from '#lib/paraglide/messages.js';
import { HttpError } from '#lib/errors.ts';

type Json = Record<string, unknown>;

export function passkeysSupported(): boolean {
	return typeof window !== 'undefined' && window.isSecureContext && typeof window.PublicKeyCredential === 'function';
}

export function fromBase64url(value: string): ArrayBuffer {
	const base64 = value.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(value.length / 4) * 4, '=');
	const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
	return bytes.buffer;
}

export function toBase64url(buffer: ArrayBuffer | ArrayBufferView): string {
	const bytes = buffer instanceof ArrayBuffer ? new Uint8Array(buffer) : new Uint8Array(buffer.buffer, buffer.byteOffset, buffer.byteLength);
	let binary = '';
	for (const byte of bytes) binary += String.fromCharCode(byte);
	return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function decodeDescriptors(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
	if (!Array.isArray(list)) return undefined;
	return list.map((item: Json) => ({ ...item, id: fromBase64url(item.id as string) }) as PublicKeyCredentialDescriptor);
}

function publicKey(options: Json): Json {
	return (options.publicKey ?? options) as Json;
}

export function creationOptions(options: Json): PublicKeyCredentialCreationOptions {
	const pk = publicKey(options);
	const user = pk.user as Json;
	return {
		...pk,
		challenge: fromBase64url(pk.challenge as string),
		user: { ...user, id: fromBase64url(user.id as string) },
		excludeCredentials: decodeDescriptors(pk.excludeCredentials)
	} as unknown as PublicKeyCredentialCreationOptions;
}

export function requestOptions(options: Json): PublicKeyCredentialRequestOptions {
	const pk = publicKey(options);
	return {
		...pk,
		challenge: fromBase64url(pk.challenge as string),
		allowCredentials: decodeDescriptors(pk.allowCredentials)
	} as unknown as PublicKeyCredentialRequestOptions;
}

export function credentialJSON(credential: PublicKeyCredential): Json {
	const response = credential.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse;
	const encoded: Json = { clientDataJSON: toBase64url(response.clientDataJSON) };
	if ('attestationObject' in response && response.attestationObject) {
		encoded.attestationObject = toBase64url(response.attestationObject);
		encoded.transports = response.getTransports?.() ?? [];
	} else {
		encoded.authenticatorData = toBase64url(response.authenticatorData);
		encoded.signature = toBase64url(response.signature);
		if (response.userHandle) encoded.userHandle = toBase64url(response.userHandle);
	}
	return {
		id: credential.id,
		rawId: toBase64url(credential.rawId),
		type: credential.type,
		response: encoded,
		clientExtensionResults: credential.getClientExtensionResults?.() ?? {},
		authenticatorAttachment: credential.authenticatorAttachment ?? undefined
	};
}

/** True when the person dismissed the prompt or it timed out; shown as a gentle notice, not an error. */
export function passkeyCancelled(err: unknown): boolean {
	return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError');
}

/** A localized, non-revealing message for a failed passkey step. */
export function passkeyErrorMessage(err: unknown): string {
	if (passkeyCancelled(err)) return m.passkeys_cancelled();
	if (err instanceof DOMException && err.name === 'InvalidStateError') return m.passkeys_alreadyOnDevice();
	if (err instanceof HttpError) {
		if (err.status === 503) return m.passkeys_unavailable();
		if (err.status === 429) return m.auth_errorRateLimit();
		if (err.status === 403) return m.passkeys_wrongPassword();
		if (err.status === 409) return err.message;
		if (err.status === 401 || err.status === 400) return m.passkeys_failed();
	}
	if (err instanceof TypeError) return m.auth_errorNetwork();
	return m.passkeys_failed();
}
