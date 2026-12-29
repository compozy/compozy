/** Repeatable numbers from ids. The same computer always gets the same island. */

const FNV_OFFSET = 2_166_136_261;
const FNV_PRIME = 16_777_619;
const UINT = 2 ** 32;

function hashOf(text: string): number {
  let hash = FNV_OFFSET;
  for (const letter of text) {
    hash = Math.imul(hash ^ letter.codePointAt(0)!, FNV_PRIME);
  }
  // A last mix, so ids that differ in one letter do not get close numbers.
  hash = Math.imul(hash ^ (hash >>> 15), 2_246_822_519);
  hash = Math.imul(hash ^ (hash >>> 13), 3_266_489_917);
  return (hash ^ (hash >>> 16)) >>> 0;
}

/** One number from 0 to 1 for a name. No order of calls changes it. */
export function chance(...parts: readonly (string | number)[]): number {
  return hashOf(parts.join("|")) / UINT;
}

export function pick<T>(items: readonly T[], ...parts: readonly (string | number)[]): T {
  return items[Math.floor(chance(...parts) * items.length)]!;
}
