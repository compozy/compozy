/** What a person does. A program can scroll or move the focus, so those events prove nothing. */
const INPUT_EVENTS = ["pointerdown", "keydown", "wheel"] as const;
const MODIFIER_KEYS = new Set(["Alt", "Control", "Meta", "Shift"]);
const WINDOW_SELECTOR = "[data-window-id]";
const THRESHOLDS = Array.from({ length: 21 }, (_, step) => step / 20);

/** Half of the notice, or a third of the screen for a notice that is taller than the screen. */
function showsEnough(entry: IntersectionObserverEntry): boolean {
  if (!entry.isIntersecting) return false;
  if (entry.intersectionRatio >= 0.5) return true;
  const screen = entry.rootBounds?.height;
  return Boolean(screen) && entry.intersectionRect.height >= (screen ?? 0) / 3;
}

/** The input went to the CompozyOS window of the notice. A toast is in no window, so all count. */
function inWindowOf(node: Element, target: EventTarget | null): boolean {
  const home = node.closest(WINDOW_SELECTOR);
  if (!home) return true;
  // With no focused control, a key goes to the page and acts on the focused window.
  if (!(target instanceof Element) || target === document.body) {
    return home.hasAttribute("data-focused");
  }
  return home.contains(target);
}

/**
 * Calls `onSeen` one time, at the first input of the person while the notice is on the screen of a
 * focused window. The watch starts when the notice arrives, so an earlier input never counts.
 */
export function watchNoticeSeen(node: Element, onSeen: () => void): () => void {
  if (typeof IntersectionObserver === "undefined") return () => undefined;
  let shown = false;
  const observer = new IntersectionObserver(
    entries => {
      const latest = entries.at(-1);
      if (latest) shown = showsEnough(latest);
    },
    { threshold: THRESHOLDS }
  );
  const onInput = (event: Event) => {
    if (!shown || !event.isTrusted) return;
    if (document.visibilityState !== "visible" || !document.hasFocus()) return;
    if (event instanceof KeyboardEvent && MODIFIER_KEYS.has(event.key)) return;
    if (!inWindowOf(node, event.target)) return;
    stop();
    onSeen();
  };
  function stop() {
    observer.disconnect();
    for (const type of INPUT_EVENTS) window.removeEventListener(type, onInput, { capture: true });
  }
  observer.observe(node);
  for (const type of INPUT_EVENTS) {
    window.addEventListener(type, onInput, { capture: true, passive: true });
  }
  return stop;
}
