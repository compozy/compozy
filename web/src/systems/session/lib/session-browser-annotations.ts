import { pendingBrowserAnnotationsStore, type BrowserScope } from "@/systems/browser";
import type { SessionPromptRequest } from "../types";

export type SessionBrowserAnnotations = NonNullable<SessionPromptRequest["browser_annotations"]>;

// MediaRecord also contains capture state and live DOM target IDs. Neither belongs on a prompt.
export function sessionBrowserAnnotations(
  sessionId: string,
  scope: BrowserScope
): SessionBrowserAnnotations {
  return pendingBrowserAnnotationsStore.get(sessionId, scope).map(({ annotation }) => {
    const {
      id,
      kind,
      tab_id,
      page_url,
      page_title,
      comment,
      target_summary,
      elements,
      region_count,
      stroke_count,
      attachment_id,
      style_changes,
    } = annotation;
    return {
      id,
      kind,
      tab_id,
      page_url,
      page_title,
      comment,
      target_summary,
      elements,
      region_count,
      stroke_count,
      attachment_id,
      style_changes: style_changes?.map(({ selector, property, before, after }) => ({
        selector,
        property,
        before,
        after,
      })),
    };
  });
}

export function acceptSessionBrowserAnnotations(
  sessionId: string,
  scope: BrowserScope,
  submitted: SessionBrowserAnnotations | undefined
) {
  for (const annotation of submitted ?? []) {
    pendingBrowserAnnotationsStore.remove(sessionId, annotation.id, scope);
  }
}

// The chat transport can be recreated between attempts. Retain the first payload by message ID.
export function createSessionBrowserDrafts(sessionId: string, scope: BrowserScope) {
  const drafts = new Map<string, SessionBrowserAnnotations>();
  return {
    prepare(messageId: string) {
      const items = drafts.get(messageId) ?? sessionBrowserAnnotations(sessionId, scope);
      drafts.set(messageId, items);
      return items;
    },
    accept(messageId: string | null) {
      if (messageId) acceptSessionBrowserAnnotations(sessionId, scope, drafts.get(messageId));
    },
  };
}
