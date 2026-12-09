import type { passkeyClient } from "@better-auth/passkey/client";

type PasskeyActions = ReturnType<ReturnType<typeof passkeyClient>["getActions"]>;
type PasskeyClient = Pick<PasskeyActions, "signIn" | "passkey">;

function supported() {
  if (!globalThis.isSecureContext || typeof PublicKeyCredential === "undefined")
    throw new Error("Passkeys need a secure connection and a compatible browser.");
}

export async function signInPasskey(client: PasskeyClient) {
  supported();
  const result = await client.signIn.passkey({ returnWebAuthnResponse: true });
  // Unknown-credential signals are optional browser synchronization. Never
  // remove a local credential after cancellation or a generic server failure.
  if (result.error?.status === 404 && PublicKeyCredential.signalUnknownCredential) {
    const credentialId = "webauthn" in result ? result.webauthn.response.id : undefined;
    if (credentialId) {
      await PublicKeyCredential.signalUnknownCredential({
        // The server rpID is the issuer hostname (see the passkey plugin in
        // auth.ts), and these pages are served from that origin.
        rpId: location.hostname,
        credentialId,
      }).catch(() => {});
    }
  }
  return result;
}

export async function registerPasskey(client: PasskeyClient) {
  supported();
  return client.passkey.addPasskey({ name: "My device" });
}
