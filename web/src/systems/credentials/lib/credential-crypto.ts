const CROCKFORD = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
const CODE_LENGTH = 12;

export async function sha256(bytes: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
  return new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", bytes));
}

/**
 * The code that two devices compare: the first 60 bits of the SHA-256 of the device subject, in
 * Crockford Base32. Each side derives it, so a changed subject shows a different code.
 */
export async function comparisonCode(deviceSubject: Uint8Array<ArrayBuffer>): Promise<string> {
  const digest = await sha256(deviceSubject);
  let code = "";
  let buffer = 0;
  let bits = 0;
  for (const byte of digest) {
    buffer = (buffer << 8) | byte;
    bits += 8;
    while (bits >= 5 && code.length < CODE_LENGTH) {
      bits -= 5;
      code += CROCKFORD[(buffer >> bits) & 31];
    }
    buffer &= (1 << bits) - 1;
    if (code.length === CODE_LENGTH) break;
  }
  return code;
}
