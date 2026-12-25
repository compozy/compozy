import {
  BACKGROUND,
  GROUPS,
  PAGES,
  type BrowserFixture,
  type Page,
} from "../browser-ux-shared/model";
import type { TabStripProps } from "../browser-ux-shared/tab-strip";

export interface TabsConfig {
  browser: BrowserFixture;
  project?: boolean;
  /** The name of the session that owns this Browser. */
  session?: string;
  signIns?: number;
  strip?: Omit<TabStripProps, "browser" | "readOnly">;
  recentlyClosed?: readonly Page[];
  notice?: "close-failed" | "streamed";
}

const orders = (from: number, count: number, fields: Partial<Page> = {}): Page[] =>
  Array.from({ length: count }, (_, index) => ({
    id: `order-${from + index}`,
    title: `Order ${from + index} · Northstar`,
    url: `http://localhost:3000/orders/${from + index}`,
    site: "orders",
    ...fields,
  }));

const LONG_NAME = "Review checkout, shipping rates and tax rules before the spring release";

const signIn: Page = { ...PAGES.staging, needsYou: true };

const folded = (id: string): BrowserFixture["groups"] =>
  BACKGROUND.groups.map(group => (group.id === id ? { ...group, collapsed: true } : group));

const video: Page = {
  id: "video",
  title: "Product tour · Northstar",
  url: "http://localhost:5173/tour",
  site: "store",
};

export const CONFIG: Record<string, TabsConfig> = {
  one: { browser: { groups: [], pages: [PAGES.mine], activeId: "mine" }, project: true },
  mine: {
    browser: {
      groups: [],
      pages: [PAGES.mine, PAGES.maps, ...orders(4102, 2)],
      activeId: "mine",
    },
    project: true,
  },
  groups: { browser: BACKGROUND },
  folded: { browser: { ...BACKGROUND, groups: folded("checkout") } },
  "folded-attention": {
    browser: { ...BACKGROUND, groups: folded("checkout"), pages: [...BACKGROUND.pages, signIn] },
    signIns: 1,
  },
  marks: {
    browser: {
      groups: BACKGROUND.groups,
      pages: [
        { ...PAGES.maps, pinned: true },
        PAGES.mine,
        { ...video, sound: "playing" },
        { ...PAGES.story, unseen: true },
        { ...PAGES.stripe, acting: true },
        { ...PAGES.confirm, asleep: true },
        { ...PAGES.contrast, loading: true },
        { ...PAGES.radio, sound: "muted" },
      ],
      activeId: "mine",
    },
  },
  overflow: {
    browser: {
      groups: BACKGROUND.groups,
      pages: [
        PAGES.mine,
        ...BACKGROUND.pages.filter(page => page.id !== "mine"),
        ...orders(4102, 14, { groupId: GROUPS.checkout.id, asleep: true }).map(page =>
          page.id === "order-4108" ? { ...page, asleep: false } : page
        ),
        ...orders(4120, 16, { groupId: GROUPS.access.id }),
      ],
      activeId: "order-4108",
    },
  },
  "long-name": {
    session: LONG_NAME,
    browser: {
      ...BACKGROUND,
      groups: BACKGROUND.groups.map(group =>
        group.id === "lead" ? { ...group, name: LONG_NAME } : group
      ),
    },
  },
  drag: { browser: BACKGROUND, strip: { dragId: "confirm" } },
  list: {
    browser: BACKGROUND,
    strip: { listOpen: true },
    recentlyClosed: [PAGES.maps, ...orders(4102, 1)],
  },
  "close-failed": { browser: BACKGROUND, notice: "close-failed" },
  streamed: { browser: BACKGROUND, notice: "streamed" },
  "read-only": { browser: BACKGROUND },
};
