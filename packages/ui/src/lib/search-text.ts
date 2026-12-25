// Accents only. A mark that spells a different letter, such as Japanese voicing, stays in the text.
const ACCENTS = /[\u0300-\u036f]|[\u1ab0-\u1aff]|[\u1dc0-\u1dff]/g;

/**
 * The form that a local filter compares: lower case and without accents, as in the search of the
 * daemon. Fold the text and the query, so `gestao` finds `Gestão` and `gestão` finds `Gestao`.
 */
export function foldSearchText(text: string): string {
  return text.normalize("NFD").replace(ACCENTS, "").toLowerCase().replaceAll("ς", "σ");
}

/** Reports whether the text has the search. Fold the search one time, before the filter reads each row. */
export function searchTextIncludes(text: string, foldedSearch: string): boolean {
  return foldSearchText(text).includes(foldedSearch);
}
