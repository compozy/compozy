/** Where a client learns that its computer or its document is in use again. */
export interface StreamWakeSources {
  events: EventTarget;
  visibility: EventTarget & { readonly hidden: boolean };
}

/** Calls `onWake` for each sign that a lost stream can connect again, until `signal` ends. */
export function listenForWake(
  onWake: () => void,
  signal: AbortSignal,
  sources?: StreamWakeSources
) {
  const events = sources?.events ?? globalThis.window;
  const visibility = sources?.visibility ?? globalThis.document;
  for (const name of ["focus", "online", "pageshow"]) {
    events?.addEventListener(name, onWake, { signal });
  }
  visibility?.addEventListener(
    "visibilitychange",
    () => {
      if (!visibility.hidden) onWake();
    },
    { signal }
  );
}
