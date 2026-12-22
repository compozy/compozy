/** Joins class names and drops empty values. Variants never overlap, so no merge step is needed. */
export function cn(...values: Array<string | false | null | undefined>): string {
  return values.filter(Boolean).join(" ");
}
