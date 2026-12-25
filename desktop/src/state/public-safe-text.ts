const SECRET_ASSIGNMENT =
  /\b(authorization|bearer|claim[_-]?token|token|password|secret|vault[_-]?(?:id|ref|reference))\b\s*[:=]\s*(?:bearer\s+)?[^\s,;]+/giu;
const BEARER_TOKEN = /\bbearer\s+[^\s,;]+/giu;

const MAXIMUM_LENGTH = 512;
const HEAD_LENGTH = 200;
const GAP = " ... ";

/** Keeps both ends of a long text. A runtime error names its cause last, after its context. */
function bounded(text: string): string {
  if (text.length <= MAXIMUM_LENGTH) return text;
  const tail = text.slice(HEAD_LENGTH + GAP.length - MAXIMUM_LENGTH);
  return `${text.slice(0, HEAD_LENGTH)}${GAP}${tail}`;
}

export function publicSafeText(value: unknown, fallback: string): string {
  if (typeof value !== "string") return fallback;
  const normalized = Array.from(value, character => {
    const codePoint = character.codePointAt(0) ?? 0;
    return codePoint <= 31 || codePoint === 127 ? " " : character;
  })
    .join("")
    .replace(SECRET_ASSIGNMENT, "$1=[redacted]")
    .replace(BEARER_TOKEN, "Bearer [redacted]")
    .trim();
  return bounded(normalized) || fallback;
}
