import type { SubagentView } from "@/systems/session/components/subagents/types";

import {
  BACKGROUND,
  EMPTY,
  GROUPS,
  PAGES,
  type BrowserFixture,
  type Page,
} from "../browser-ux-shared/model";
import type { BrowserStep } from "../browser-ux-shared/browser-steps";
import type { SignInOutcome, SignInRequest } from "../browser-ux-shared/sign-in-card";

export interface SessionConfig {
  browser: BrowserFixture;
  split?: boolean;
  requests?: readonly SignInRequest[];
  outcome?: SignInOutcome;
  /** The operator is in another session while this one browses. */
  elsewhere?: boolean;
  unavailable?: boolean;
  finished?: boolean;
  /** Text the operator is writing when an agent shows a page. */
  writing?: string;
  thread?: "steps";
  /** The session has not delegated work. */
  quiet?: boolean;
}

const signInPage: Page = { ...PAGES.staging, needsYou: true };

const stagingRequest: SignInRequest = {
  id: "staging",
  page: signInPage,
  from: GROUPS.checkout.name,
  seed: "reviewer",
  reason: "It compares the staging checkout with your branch.",
  expires: "in 14 min",
};

const paymentsPage: Page = {
  id: "payments",
  title: "Sign in · Payments sandbox",
  url: "https://sandbox.payments.example/login",
  site: "staging",
  groupId: "access",
  needsYou: true,
};

const paymentsRequest: SignInRequest = {
  id: "payments",
  page: paymentsPage,
  from: GROUPS.access.name,
  seed: "accessibility",
  reason: "It checks the hosted card fields with a keyboard.",
  expires: "in 9 min",
};

const withSignIn: BrowserFixture = {
  ...BACKGROUND,
  pages: [...BACKGROUND.pages, signInPage],
};

const asleep: BrowserFixture = {
  ...BACKGROUND,
  groups: BACKGROUND.groups.map(group => ({ ...group, finished: group.id !== "lead" })),
  pages: BACKGROUND.pages.map(page => ({
    ...page,
    acting: false,
    loading: false,
    asleep: Boolean(page.groupId) && page.groupId !== "lead",
  })),
};

const shown: BrowserFixture = {
  ...BACKGROUND,
  pages: BACKGROUND.pages.map(page =>
    page.id === "confirm" ? { ...page, acting: true } : { ...page, acting: false }
  ),
  activeId: "confirm",
};

const many: BrowserFixture = {
  ...BACKGROUND,
  pages: [
    ...BACKGROUND.pages,
    ...Array.from({ length: 112 }, (_, index): Page => ({
      id: `order-${index}`,
      title: `Order ${4100 + index} · Northstar`,
      url: `http://localhost:3000/orders/${4100 + index}`,
      site: "orders",
      groupId: "checkout",
      asleep: true,
    })),
  ],
};

export const CONFIG: Record<string, SessionConfig> = {
  background: { browser: BACKGROUND },
  split: { browser: BACKGROUND, split: true },
  "agent-shows": {
    browser: shown,
    split: true,
    writing: "Also keep the coupon field closed until someone",
  },
  elsewhere: { browser: BACKGROUND, elsewhere: true },
  "sign-in": { browser: withSignIn, requests: [stagingRequest] },
  "two-sign-ins": {
    browser: { ...withSignIn, pages: [...withSignIn.pages, paymentsPage] },
    requests: [stagingRequest, paymentsRequest],
  },
  "sign-in-expired": { browser: BACKGROUND, requests: [stagingRequest], outcome: "expired" },
  "sign-in-done": { browser: BACKGROUND, requests: [stagingRequest], outcome: "done" },
  steps: { browser: asleep, thread: "steps", finished: true },
  finished: { browser: asleep, finished: true },
  sound: {
    browser: {
      ...asleep,
      pages: asleep.pages.map(page => (page.id === "story" ? { ...page, sound: "playing" } : page)),
    },
    finished: true,
  },
  many: { browser: many },
  empty: { browser: EMPTY, quiet: true },
  unavailable: { browser: EMPTY, quiet: true, unavailable: true },
};

export const STEPS: readonly BrowserStep[] = [
  { id: "open", verb: "Opened", page: PAGES.story, link: "show" },
  { id: "click", verb: "Clicked", page: PAGES.story, detail: "Mobile, 390 px" },
  { id: "image", verb: "Captured", page: PAGES.mine, link: "show", image: "ready" },
  { id: "old", verb: "Captured", page: PAGES.confirm, link: "show", image: "expired" },
  {
    id: "closed",
    verb: "Closed",
    page: { ...PAGES.maps, title: "Shipping zones · Northstar" },
    link: "reopen",
  },
];

function subagent(
  id: string,
  title: string,
  agent: string,
  status: "running" | "waiting" | "completed",
  progress: string
): SubagentView {
  const done = status === "completed";
  return {
    id,
    parent_session_id: "sess-checkout",
    child_session_id: `sess-${id}`,
    title,
    role: title,
    status,
    origin: "delegated",
    work_state: done ? "result_available" : "working",
    child_activity: done ? "idle" : "working",
    progress: done ? "" : progress,
    result_preview: done ? progress : "",
    error: null,
    delivery: done ? "delivered" : "pending",
    runtime: {
      agent,
      provider: "claude",
      model: "Claude Sonnet 5.6",
      reasoning_effort: "medium",
      acp_session_id: `acp-${id}`,
    },
    started_at: new Date(Date.now() - 134_000).toISOString(),
    settled_at: done ? new Date(Date.now() - 20_000).toISOString() : null,
    updated_at: new Date(Date.now() - 20_000).toISOString(),
    created_at: new Date(Date.now() - 134_000).toISOString(),
    usage: { tool_uses: 9, total_tokens: 18_400 },
  } as unknown as SubagentView;
}

export function subagentsFor(config: SessionConfig): readonly SubagentView[] {
  const waiting = config.requests && !config.outcome ? config.requests.map(item => item.from) : [];
  const progress = (name: string, text: string) =>
    waiting.includes(name) ? "Waiting for you to sign in" : text;
  const status = (name: string) =>
    config.finished ? "completed" : waiting.includes(name) ? "waiting" : "running";
  return [
    subagent(
      "checkout",
      GROUPS.checkout.name,
      "reviewer",
      status(GROUPS.checkout.name),
      config.finished
        ? "The total stays visible at 390 px. One spacing issue remains."
        : progress(GROUPS.checkout.name, "Reading Style the Payment Element")
    ),
    subagent(
      "access",
      GROUPS.access.name,
      "accessibility",
      status(GROUPS.access.name),
      config.finished
        ? "Card fields pass. The error text needs more contrast."
        : progress(GROUPS.access.name, "Opening Radio Group Pattern")
    ),
  ];
}
