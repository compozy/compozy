import { SESSION_KINDS } from "@/data/sessions";

import {
  NO_FILTER,
  NO_LABEL,
  isLabelFacet,
  isScopeFacet,
  parseModelValue,
  type SessionListFilter,
  type FilterFacet,
} from "./session-list-filter";
import { foldsAt, type SessionFolds } from "./session-list-items";
import type { FoldDepth } from "./session-view";

function record(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function read(text: string | undefined): Record<string, unknown> | null {
  if (!text) return null;
  try {
    const saved: unknown = JSON.parse(text);
    return record(saved) ? saved : null;
  } catch {
    return null;
  }
}

function validKeys(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(key => typeof key === "string" && key.length > 0);
}

function validFacet(facet: string): facet is FilterFacet {
  return (
    facet === "computer" ||
    facet === "profile" ||
    facet === "type" ||
    facet === "model" ||
    facet === "project" ||
    facet === "agent" ||
    isLabelFacet(facet)
  );
}

/** A partial filter can select the wrong sessions. Discard the whole filter on invalid data. */
export function parseFilter(text: string | undefined): SessionListFilter {
  const saved = read(text);
  if (!saved) return NO_FILTER;
  const { facets, automation, unlabeled } = saved;
  if (!record(facets) || typeof automation !== "boolean" || typeof unlabeled !== "boolean") {
    return NO_FILTER;
  }
  const filter: SessionListFilter = { facets: {}, automation, unlabeled };
  for (const [facet, choice] of Object.entries(facets)) {
    if (!validFacet(facet) || !record(choice)) return NO_FILTER;
    const { match, values } = choice;
    if ((match !== "is" && match !== "is_not") || !validKeys(values)) return NO_FILTER;
    const unique = new Set(values);
    if (unique.size !== values.length) return NO_FILTER;
    if (isScopeFacet(facet)) {
      if (match !== "is" || values.length !== 1) return NO_FILTER;
    } else if (facet === "type") {
      if (!values.every(value => SESSION_KINDS.some(kind => kind === value))) return NO_FILTER;
    } else if (facet === "model") {
      if (!values.every(value => parseModelValue(value) !== null)) return NO_FILTER;
    } else if (isLabelFacet(facet)) {
      if (unlabeled && values.length > 0) return NO_FILTER;
      if (unique.has(NO_LABEL) && (match !== "is" || values.length !== 1)) return NO_FILTER;
    }
    filter.facets[facet] = { match, values };
  }
  return filter;
}

/** A new depth supersedes all manual choices, including "Show more". */
export function parseFolds(text: string | undefined, depth: FoldDepth): SessionFolds {
  const saved = read(text);
  if (saved?.depth !== depth || !record(saved.open) || !validKeys(saved.more))
    return foldsAt(depth);
  const open = new Map<string, boolean>();
  for (const [key, value] of Object.entries(saved.open)) {
    if (typeof value !== "boolean") return foldsAt(depth);
    open.set(key, value);
  }
  return { depth, open, more: new Set(saved.more) };
}
