import type { BrowserPageTab } from "../lib/browser-tab-groups";

function tile(fill: string, mark: string) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="${fill}"/>${mark}</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
const letter = (text: string, size: number) =>
  `<text x="32" y="${32 + size * 0.36}" font-family="Helvetica,Arial,sans-serif" font-weight="700" font-size="${size}" text-anchor="middle" fill="#fff">${text}</text>`;
const bag =
  '<path d="M24 20v-4a8 8 0 0 1 16 0v4M16 28q0-10 16-10t16 10v22q-16 5-32 0z" fill="none" stroke="#fff" stroke-width="5" stroke-linejoin="round"/><path d="M23 39h18" stroke="#fff" stroke-width="5"/>';

/** Site icons, as the data URIs that the daemon serves. */
const icons = {
  store: tile("#20554a", bag),
  staging: tile("#7a5a1e", bag),
  orders: tile("#2b4a7d", bag),
  storybook: tile("#d8437c", letter("S", 42)),
  stripe: tile("#5b52e0", '<path d="M16 26 48 16v11L16 38zM16 42l32-10v10L16 52z" fill="#fff"/>'),
  w3c: tile("#1d5f9e", letter("W3", 28)),
};

type Group = BrowserPageTab["group"];
const operator: Group = { key: "operator", label: "", color: 0, order: 0 };
const lead: Group = { key: "agent:lead", label: "Review checkout", color: 1, order: 1 };
const checkout: Group = { key: "agent:checkout", label: "Checkout reviewer", color: 2, order: 2 };
const access: Group = { key: "agent:access", label: "Accessibility reviewer", color: 3, order: 3 };

function page(
  id: string,
  title: string,
  url: string,
  icon: keyof typeof icons,
  group: Group = operator
): BrowserPageTab {
  return {
    id,
    title,
    url,
    icon: icons[icon],
    group,
    position: 0,
    pinned: false,
    asleep: false,
    loading: false,
    acting: false,
    needsYou: false,
    unseen: false,
    canClose: true,
  };
}

const store = "http://localhost:5173";
export const browserPages = {
  mine: page("mine", "Checkout · Northstar", store + "/checkout", "store"),
  maps: page("maps", "Shipping zones · Northstar", store + "/shipping", "store"),
  tour: page("tour", "Product tour · Northstar", store + "/tour", "store"),
  story: page(
    "story",
    "Payment form · Storybook",
    "http://localhost:6006/?path=/story/payment-form",
    "storybook",
    lead
  ),
  stripe: page(
    "stripe",
    "Style the Payment Element · Stripe Docs",
    "https://docs.stripe.com/elements/appearance-api",
    "stripe",
    checkout
  ),
  confirm: page(
    "confirm",
    "Order confirmed · Northstar",
    store + "/confirmation",
    "store",
    checkout
  ),
  staging: page(
    "staging",
    "Team sign-in · Staging",
    "https://staging.northstar.example/login",
    "staging",
    checkout
  ),
  contrast: page(
    "contrast",
    "Contrast (Minimum) · WCAG 2.2",
    "https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum",
    "w3c",
    access
  ),
  radio: page(
    "radio",
    "Radio Group Pattern · ARIA APG",
    "https://www.w3.org/WAI/ARIA/apg/patterns/radio",
    "w3c",
    access
  ),
};

function orders(from: number, count: number, fields: Partial<BrowserPageTab> = {}) {
  return Array.from({ length: count }, (_, index) => ({
    ...page(
      `order-${from + index}`,
      `Order ${from + index} · Northstar`,
      `http://localhost:3000/orders/${from + index}`,
      "orders"
    ),
    ...fields,
  }));
}

/** Two subagents browse in the background. The operator reads their own page. */
const background: BrowserPageTab[] = [
  browserPages.mine,
  browserPages.story,
  { ...browserPages.stripe, acting: true },
  browserPages.confirm,
  browserPages.contrast,
  { ...browserPages.radio, loading: true },
];
const signIn = { ...browserPages.staging, needsYou: true };

export interface BrowserTabsFixture {
  tabs: BrowserPageTab[];
  activeId?: string;
  collapsed?: string[];
  closed?: BrowserPageTab[];
  listOpen?: boolean;
  readOnly?: boolean;
  /** The daemon refuses to close these tabs, so they return to the strip. */
  stuck?: string[];
}

const longName = "Review checkout, shipping rates and tax rules before the spring release";

const fixtures = {
  groups: { tabs: background },
  one: { tabs: [browserPages.mine] },
  mine: { tabs: [browserPages.mine, browserPages.maps, ...orders(4102, 2)] },
  collapsed: { tabs: background, collapsed: [checkout.key] },
  "collapsed-attention": { tabs: [...background, signIn], collapsed: [checkout.key] },
  marks: {
    tabs: [
      { ...browserPages.maps, pinned: true },
      browserPages.mine,
      { ...browserPages.tour, sound: "playing" },
      { ...browserPages.story, unseen: true },
      { ...browserPages.stripe, acting: true },
      { ...browserPages.confirm, asleep: true },
      { ...browserPages.contrast, loading: true },
      { ...browserPages.radio, sound: "muted" },
    ],
  },
  overflow: {
    tabs: [
      ...background,
      ...orders(4102, 14, { group: checkout }).map(tab => ({
        ...tab,
        asleep: tab.id !== "order-4108",
      })),
      ...orders(4120, 16, { group: access }),
    ],
    activeId: "order-4108",
  },
  "long-name": {
    tabs: background.map(tab =>
      tab.group === lead ? { ...tab, group: { ...lead, label: longName } } : tab
    ),
  },
  deleted: {
    tabs: background.map(tab =>
      tab.group === access ? { ...tab, group: { ...access, label: "" } } : tab
    ),
  },
  list: { tabs: background, closed: [browserPages.maps, ...orders(4102, 1)], listOpen: true },
  "close-failed": { tabs: background, stuck: ["confirm"] },
  "read-only": { tabs: background, readOnly: true },
} satisfies Record<string, BrowserTabsFixture>;

export type BrowserTabsState = keyof typeof fixtures;

export function browserTabsFixture(state: string): BrowserTabsFixture {
  const fixture: BrowserTabsFixture =
    state in fixtures ? fixtures[state as BrowserTabsState] : fixtures.groups;
  return {
    ...fixture,
    activeId: fixture.activeId ?? "mine",
    tabs: fixture.tabs.map((tab, position) => ({ ...tab, position })),
  };
}

/** Start in a session Browser: one agent waits for a sign-in, and one page sleeps. */
export const startTabs = [
  ...background.map(tab => (tab.id === "confirm" ? { ...tab, asleep: true } : tab)),
  signIn,
].map((tab, position) => ({ ...tab, position }));

export const manyStartTabs = [...startTabs, ...orders(4102, 44)].map((tab, position) => ({
  ...tab,
  position,
}));
