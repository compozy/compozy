/**
 * The marks that the daemon also removes (`searchtext.Fold`). Marks that spell a different letter,
 * such as Japanese voicing, stay.
 */
const ACCENT_MARKS = /[\u0300-\u036f]|[\u1ab0-\u1aff]|[\u1dc0-\u1dff]/g;

/** The text without its accents: "Revisão" reads as "Revisao". */
export function stripAccents(text: string): string {
  return text.normalize("NFD").replace(ACCENT_MARKS, "");
}
