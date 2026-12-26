import { createStore } from "@xstate/store";

export const PROJECT_APPROVAL_STORAGE_PREFIX = "compozy.project-approval.";

// A missing key has not been read yet. A null value means the notice can appear.
type Dismissals = Partial<Record<string, string | null>>;

function persistDismissal(key: string, signature: string | null) {
  try {
    if (signature === null) localStorage.removeItem(key);
    else localStorage.setItem(key, signature);
  } catch {
    // The store retains the change for this window when storage is unavailable.
  }
}

export const projectApprovalNoticeStore = createStore({
  context: { dismissals: {} as Dismissals },
  on: {
    dismissalRead: (
      { dismissals },
      { key, signature }: { key: string; signature: string | null }
    ) => ({
      dismissals: { ...dismissals, [key]: signature },
    }),
    storageCleared: () => ({ dismissals: {} }),
    dismissed: (
      { dismissals },
      { key, signature }: { key: string; signature: string },
      enqueue
    ) => {
      enqueue.effect(() => persistDismissal(key, signature));
      return { dismissals: { ...dismissals, [key]: signature } };
    },
    declarationsChanged: (
      { dismissals },
      { key, previous }: { key: string; previous: string },
      enqueue
    ) => {
      if (dismissals[key] !== previous) return;
      enqueue.effect(() => persistDismissal(key, null));
      return { dismissals: { ...dismissals, [key]: null } };
    },
  },
});

export function readProjectApprovalDismissal(key: string) {
  let signature: string | null = null;
  try {
    signature = localStorage.getItem(key);
  } catch {
    // Storage can be disabled for the entire window.
  }
  projectApprovalNoticeStore.trigger.dismissalRead({ key, signature });
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === null) projectApprovalNoticeStore.trigger.storageCleared();
    else if (event.key.startsWith(PROJECT_APPROVAL_STORAGE_PREFIX)) {
      projectApprovalNoticeStore.trigger.dismissalRead({
        key: event.key,
        signature: event.newValue,
      });
    }
  });
}
