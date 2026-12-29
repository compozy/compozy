/** Choices that depend only on an id, so nothing changes when another session starts. */

const PRIME = 16_777_619;
const MIX = 0x5bd1e995;

function hash(text: string, seed: number): number {
  let value = seed;
  for (const letter of text) value = Math.imul(value ^ letter.charCodeAt(0), PRIME);
  value = Math.imul(value ^ (value >>> 13), MIX);
  return (value ^ (value >>> 15)) >>> 0;
}

export function pick<T>(options: readonly T[], id: string, seed: number): T {
  return options[hash(id, seed) % options.length]!;
}

/** A stable number from 0 up to 1. */
export function share(id: string, seed: number): number {
  return hash(id, seed) / 2 ** 32;
}
