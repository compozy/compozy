import { createStoreLogic } from "@xstate/store";

const STORAGE_KEY = "compozy:browser:collapsed-groups:v1";
/** Groups of ended sessions leave no event here, so the oldest entries go first. */
const LIMIT = 200;

interface GroupCollapseContext {
  /** The collapsed groups of every Browser, the newest last. */
  collapsed: readonly string[];
}

/** Names one group of one Browser. `view` comes from `browserViewKey`. */
export function browserGroupCollapseKey(view: string, group: string) {
  return view + "/" + group;
}

function read(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "[]");
    return Array.isArray(saved) ? saved.filter(key => typeof key === "string") : [];
  } catch {
    return [];
  }
}

function write(collapsed: readonly string[]) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(collapsed));
  } catch {
    // The choice still applies until this page reloads.
  }
}

export const browserGroupCollapseLogic = createStoreLogic({
  context: (input: { collapsed: readonly string[] }): GroupCollapseContext => ({
    collapsed: input.collapsed,
  }),
  on: {
    groupToggled: (context, { key }: { key: string }, enqueue) => {
      const others = context.collapsed.filter(item => item !== key);
      const collapsed =
        others.length < context.collapsed.length ? others : [...others, key].slice(-LIMIT);
      enqueue.effect(() => write(collapsed));
      return { ...context, collapsed };
    },
  },
});

/** Which groups this client shows folded. The daemon and the other clients do not know it. */
export const browserGroupCollapseStore = browserGroupCollapseLogic.createStore({
  collapsed: read(),
});
