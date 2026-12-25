/** The draft's Browser: pages in one window, in one group for each agent that opened them. */

export type SiteId =
  | "store"
  | "storybook"
  | "stripe"
  | "w3c"
  | "staging"
  | "orders"
  | "maps"
  | "start";

export interface Page {
  id: string;
  title: string;
  url: string;
  site: SiteId;
  /** The group of the agent that opened it; a page of the operator has none. */
  groupId?: string;
  pinned?: boolean;
  asleep?: boolean;
  loading?: boolean;
  /** An agent acts on the page now. */
  acting?: boolean;
  /** The page waits for the operator, for example to sign in. */
  needsYou?: boolean;
  sound?: "playing" | "muted";
  /** An agent asked to show this page and the operator has not looked at it. */
  unseen?: boolean;
}

export interface PageGroup {
  id: string;
  /** The session name: the group's label. */
  name: string;
  color: 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;
  collapsed?: boolean;
  /** The agent session finished; its pages sleep. */
  finished?: boolean;
}

export interface BrowserFixture {
  pages: readonly Page[];
  groups: readonly PageGroup[];
  activeId: string;
}

export const PROJECT = "northstar";
export const SESSION = "Review checkout";

export const GROUPS = {
  lead: { id: "lead", name: SESSION, color: 1 },
  checkout: { id: "checkout", name: "Checkout reviewer", color: 2 },
  access: { id: "access", name: "Accessibility reviewer", color: 3 },
} as const satisfies Record<string, PageGroup>;

export const PAGES = {
  mine: {
    id: "mine",
    title: "Checkout · Northstar",
    url: "http://localhost:5173/checkout",
    site: "store",
  },
  maps: {
    id: "maps",
    title: "Shipping zones · Northstar",
    url: "http://localhost:5173/shipping",
    site: "store",
  },
  story: {
    id: "story",
    title: "Payment form · Storybook",
    url: "http://localhost:6006/?path=/story/payment-form",
    site: "storybook",
    groupId: "lead",
  },
  stripe: {
    id: "stripe",
    title: "Style the Payment Element · Stripe Docs",
    url: "https://docs.stripe.com/elements/appearance-api",
    site: "stripe",
    groupId: "checkout",
  },
  confirm: {
    id: "confirm",
    title: "Order confirmed · Northstar",
    url: "http://localhost:5173/confirmation",
    site: "store",
    groupId: "checkout",
  },
  staging: {
    id: "staging",
    title: "Team sign-in · Staging",
    url: "https://staging.northstar.example/login",
    site: "staging",
    groupId: "checkout",
  },
  contrast: {
    id: "contrast",
    title: "Contrast (Minimum) · WCAG 2.2",
    url: "https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum",
    site: "w3c",
    groupId: "access",
  },
  radio: {
    id: "radio",
    title: "Radio Group Pattern · ARIA APG",
    url: "https://www.w3.org/WAI/ARIA/apg/patterns/radio",
    site: "w3c",
    groupId: "access",
  },
} as const satisfies Record<string, Page>;

/** Two subagents browse in the background; the operator reads their own page. */
export const BACKGROUND: BrowserFixture = {
  groups: [GROUPS.lead, GROUPS.checkout, GROUPS.access],
  pages: [
    PAGES.mine,
    PAGES.story,
    { ...PAGES.stripe, acting: true },
    PAGES.confirm,
    PAGES.contrast,
    { ...PAGES.radio, loading: true },
  ],
  activeId: "mine",
};

export const EMPTY: BrowserFixture = { groups: [], pages: [], activeId: "" };

export function hostOf(url: string): string {
  return url.replace(/^https?:\/\//i, "").split(/[/?#]/)[0] ?? "";
}

export function groupColor(group: PageGroup): string {
  return `var(--bux-group-${group.color})`;
}

export type Mark = "attention" | "running";

/** The loudest mark of a set of pages: the operator's turn before an agent's work. */
export function loudestMark(pages: readonly Page[]): Mark | undefined {
  if (pages.some(page => page.needsYou)) return "attention";
  return pages.some(page => page.acting) ? "running" : undefined;
}

/** What a screen reader says for a tab. */
export function pageSummary(page: Page, group?: PageGroup): string {
  return [
    page.title,
    group && `opened by ${group.name}`,
    page.needsYou && "needs you",
    page.acting && "in use",
    page.asleep && "asleep",
    page.sound === "playing" && "playing sound",
    page.sound === "muted" && "muted",
    page.unseen && "not viewed yet",
  ]
    .filter(Boolean)
    .join(", ");
}

/** The hairline goes away next to a plate: the plate is already an edge. */
export function isDivided(pages: readonly Page[], index: number, activeId: string): boolean {
  const page = pages[index];
  const before = pages[index - 1];
  return Boolean(page && before && !before.pinned) && ![page?.id, before?.id].includes(activeId);
}
