import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { normalizeComputerId, onAccountScopeEvicted } from "@/lib/computer-scope";
import type { BrowserScope, PendingBrowserAnnotation } from "../types";

const empty: readonly PendingBrowserAnnotation[] = [];
const items = new Map<string, readonly PendingBrowserAnnotation[]>();
const listeners = new Set<() => void>();

function key(session: string, scope: BrowserScope) {
  return JSON.stringify([
    normalizeComputerId(scope.computerId),
    scope.profile ?? "",
    scope.workspaceId,
    session,
  ]);
}
function update(id: string, next: readonly PendingBrowserAnnotation[]) {
  if (next.length) items.set(id, next);
  else items.delete(id);
  for (const listener of listeners) listener();
}

export const pendingBrowserAnnotationsStore = {
  subscribe(listener: () => void) {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  get(targetSessionId: string, scope: BrowserScope) {
    return items.get(key(targetSessionId, scope)) ?? empty;
  },
  add(item: PendingBrowserAnnotation) {
    if (!item.targetSessionId || !item.workspaceId || !item.annotation.id)
      throw new Error(
        m.browser_select_a_target_session_for_the_annotation({}, { locale: getLocale() })
      );
    const id = key(item.targetSessionId, item);
    const current = items.get(id) ?? empty;
    if (!current.some(saved => saved.annotation.id === item.annotation.id))
      update(id, [...current, item]);
  },
  remove(targetSessionId: string, annotationId: string, scope: BrowserScope) {
    const id = key(targetSessionId, scope);
    update(
      id,
      (items.get(id) ?? empty).filter(item => item.annotation.id !== annotationId)
    );
  },
  clear(targetSessionId: string, scope: BrowserScope) {
    update(key(targetSessionId, scope), empty);
  },
};
onAccountScopeEvicted(() => {
  items.clear();
  for (const listener of listeners) listener();
});
