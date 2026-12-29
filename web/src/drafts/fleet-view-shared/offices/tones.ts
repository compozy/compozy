/** The color of each office. Every tone has its hue in `offices.css`. */
import { hashOf } from "./iso";

const TONES = [
  "sand",
  "sage",
  "violet",
  "sea",
  "rose",
  "olive",
  "indigo",
  "clay",
  "teal",
  "plum",
] as const;
export type Tone = (typeof TONES)[number];

/** A salt that gives the computers of one fleet different tones as often as possible. */
const TONE_SALT = "office-3d06m:";

const taken = new Map<string, Tone>();

/**
 * The tone of a computer. Its id picks one, and a second computer with the same pick gets the
 * next free tone. A computer keeps its tone while the page is open.
 */
export function toneOf(computerId: string): Tone {
  const known = taken.get(computerId);
  if (known) return known;
  const first = hashOf(TONE_SALT + computerId) % TONES.length;
  const used = new Set(taken.values());
  const order = TONES.map((_, step) => TONES[(first + step) % TONES.length]!);
  const tone = order.find(name => !used.has(name)) ?? order[0]!;
  taken.set(computerId, tone);
  return tone;
}
