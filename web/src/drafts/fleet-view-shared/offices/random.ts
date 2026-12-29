/** Numbers that look random and are always the same for one text. */
import { hashOf } from "./iso";

const STEP = 0x6d2b79f5;
const RANGE = 4_294_967_296;

/** Each call gives the next number from 0 to 1. */
export function randomOf(text: string): () => number {
  let state = hashOf(text);
  return () => {
    state = (state + STEP) | 0;
    let mixed = Math.imul(state ^ (state >>> 15), state | 1);
    mixed ^= mixed + Math.imul(mixed ^ (mixed >>> 7), mixed | 61);
    return ((mixed ^ (mixed >>> 14)) >>> 0) / RANGE;
  };
}

/** The same things in the order of this office. */
export function shuffled<T extends string>(things: readonly T[], salt: string): readonly T[] {
  return things
    .map(thing => ({ thing, order: hashOf(salt + thing) }))
    .sort((a, b) => a.order - b.order)
    .map(({ thing }) => thing);
}
