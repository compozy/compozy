import { protoHref, setParam } from "@protohq/cli";

/**
 * Moves the active prototype to another state and dispatches `popstate` so the dev
 * render origin's second `@protohq/cli` instance observes the parameter change.
 */
export function goToState(state: string) {
  setParam("state", state);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

/** Navigates to another draft slug in the gallery. */
export function goToDraft(slug: string, state?: string) {
  window.location.assign(protoHref(slug, state));
}
