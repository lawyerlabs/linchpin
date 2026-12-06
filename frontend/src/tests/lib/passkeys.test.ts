import { describe, expect, it } from 'vitest';
import { HttpError } from '#lib/errors.ts';
import { credentialJSON, fromBase64url, passkeyCancelled, passkeyErrorMessage, requestOptions, toBase64url } from '#lib/passkeys.ts';

describe('passkey helpers', () => {
	it('round-trips base64url without padding', () => {
		for (const bytes of [[], [0], [251, 255], [1, 2, 3, 4, 5]]) {
			const encoded = toBase64url(new Uint8Array(bytes));
			expect(encoded).not.toMatch(/[+/=]/);
			expect(Array.from(new Uint8Array(fromBase64url(encoded)))).toEqual(bytes);
		}
	});

	it('decodes request options for discoverable sign-in', () => {
		const options = requestOptions({ publicKey: { challenge: 'AQID', rpId: 'localhost', userVerification: 'required' } });
		expect(new Uint8Array(options.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]));
		expect(options.allowCredentials).toBeUndefined();
		expect(options.rpId).toBe('localhost');
	});

	it('encodes an assertion with its user handle', () => {
		const buf = (n: number) => new Uint8Array([n]).buffer;
		const json = credentialJSON({
			id: 'AQ',
			rawId: buf(1),
			type: 'public-key',
			authenticatorAttachment: null,
			getClientExtensionResults: () => ({}),
			response: { clientDataJSON: buf(2), authenticatorData: buf(3), signature: buf(4), userHandle: buf(5) }
		} as unknown as PublicKeyCredential);
		expect(json.response).toEqual({ clientDataJSON: 'Ag', authenticatorData: 'Aw', signature: 'BA', userHandle: 'BQ' });
	});

	it('maps failures to non-revealing messages', () => {
		expect(passkeyCancelled(new DOMException('x', 'NotAllowedError'))).toBe(true);
		expect(passkeyCancelled(new Error('x'))).toBe(false);
		expect(passkeyErrorMessage(new HttpError('Passkey verification failed', 401))).toMatch(/could not be verified/);
		expect(passkeyErrorMessage(new HttpError('x', 503))).toMatch(/not set up/);
		expect(passkeyErrorMessage(new HttpError('x', 403))).toMatch(/password is not correct/);
		expect(passkeyErrorMessage(new DOMException('x', 'InvalidStateError'))).toMatch(/already has a passkey/);
	});
});
