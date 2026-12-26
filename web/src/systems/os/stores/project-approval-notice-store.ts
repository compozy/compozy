import { createStore } from "@xstate/store";

export const PROJECT_APPROVAL_STORAGE_PREFIX = "compozy.project-approval.";

interface Notice {
  observed?: string;
  dismissed: string | null;
}

type Notices = Partial<Record<string, Notice>>;
type Signature = { key: string; signature: string };

function persistDismissal({ key, signature }: Signature) {
  try {
    localStorage.setItem(key, signature);
  } catch {
    // The store retains the change for this window when storage is unavailable.
  }
}

function forgetDismissal(key: string, previous: string) {
  try {
    // A newer write can arrive before its storage event.
    if (localStorage.getItem(key) === previous) localStorage.removeItem(key);
  } catch {
    // The in-memory dismissal has already expired.
  }
}

export const projectApprovalNoticeStore = createStore({
  context: { notices: {} as Notices },
  on: {
    dismissalRead: (
      { notices },
      { key, signature }: { key: string; signature: string | null }
    ) => ({
      notices: { ...notices, [key]: { ...notices[key], dismissed: signature } },
    }),
    storageCleared: () => ({ notices: {} }),
    dismissed: ({ notices }, { key, signature }: Signature, enqueue) => {
      enqueue.effect(() => persistDismissal({ key, signature }));
      return { notices: { ...notices, [key]: { observed: signature, dismissed: signature } } };
    },
    declarationsObserved: ({ notices }, { key, signature }: Signature, enqueue) => {
      const notice = notices[key];
      if (!notice || notice.observed === signature) return;
      // Only expire a dismissal for the set this window actually replaced.
      const previous = notice.dismissed;
      const expired = previous !== null && previous === notice.observed;
      if (expired) enqueue.effect(() => forgetDismissal(key, previous));
      return {
        notices: {
          ...notices,
          [key]: { observed: signature, dismissed: expired ? null : previous },
        },
      };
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
