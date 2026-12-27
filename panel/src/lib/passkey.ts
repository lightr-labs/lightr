import type { components } from "@/lib/api/schema";

type Options = components["schemas"]["PasskeyLoginOptions"];
type VerifyPayload = components["schemas"]["PasskeyLoginVerify"];

function base64UrlToBytes(raw: string): Uint8Array<ArrayBuffer> {
  const padded = raw.replace(/-/g, "+").replace(/_/g, "/");
  const pad = padded.length % 4 === 0 ? "" : "=".repeat(4 - (padded.length % 4));
  const bin = atob(padded + pad);
  const buffer = new ArrayBuffer(bin.length);
  const bytes = new Uint8Array(buffer);
  for (let i = 0; i < bin.length; i += 1) {
    bytes[i] = bin.charCodeAt(i);
  }
  return bytes;
}

function bufferToBase64Url(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf);
  let bin = "";
  for (let i = 0; i < bytes.length; i += 1) {
    bin += String.fromCharCode(bytes[i] ?? 0);
  }
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function supportsPasskeys(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.PublicKeyCredential !== "undefined" &&
    typeof navigator !== "undefined" &&
    typeof navigator.credentials?.get === "function"
  );
}

export async function startPasskeyAssertion(
  opts: Options,
): Promise<VerifyPayload> {
  if (!supportsPasskeys()) {
    throw new Error("Passkeys are not supported in this browser.");
  }

  const cred = await navigator.credentials.get({
    publicKey: {
      challenge: base64UrlToBytes(opts.challenge),
      rpId: opts.rpId,
      userVerification: "preferred",
      timeout: 60_000,
    },
  });

  if (!(cred instanceof PublicKeyCredential)) {
    throw new Error("Passkey verification was cancelled.");
  }

  const resp = cred.response as AuthenticatorAssertionResponse;
  return {
    challenge: opts.challenge,
    credential_id: cred.id,
    client_data_json: bufferToBase64Url(resp.clientDataJSON),
    auth_data: bufferToBase64Url(resp.authenticatorData),
    signature: bufferToBase64Url(resp.signature),
  };
}
