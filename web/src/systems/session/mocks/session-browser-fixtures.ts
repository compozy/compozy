/** Browser signals of a session, shared by the prototypes and the tests of its views. */
import type { BrowserLoginRequest, BrowserTab } from "@/systems/browser";
import type { OperationResponse } from "@/lib/api-contract";
import type { BrowserStepImageState } from "../components/session-browser-step-view";
import type { BrowserStepLinkKind } from "../hooks/use-session-browser-step";
import type { SessionSignIn } from "../hooks/use-session-sign-in-requests";
import type { SessionBrowserSummary } from "../lib/session-browser-summary";

const REVIEWER = "Checkout reviewer";
const ACCESS = "Accessibility pass";

/** The daemon's list of the sign-ins that wait, from single requests and their pages. */
export function pendingLoginsFixture(
  ...waiting: Array<{ login: BrowserLoginRequest; tab: BrowserTab; agent: string }>
): OperationResponse<"browserLoginList", 200> {
  return {
    requests: waiting.map(({ login, tab, agent }) => {
      const { url: _url, title: _title, ...request } = login;
      return {
        ...request,
        agent: { session_id: login.session_id, label: agent },
        home_session_id: tab.home_session_id,
        tab,
      };
    }),
  };
}

const QUIET: SessionBrowserSummary = {
  count: 5,
  waiting: [],
  needs: [],
  acting: [],
  audible: false,
  unavailable: false,
};

export interface SessionBrowserButtonFixture {
  summary: SessionBrowserSummary;
  open?: boolean;
}

export const SESSION_BROWSER_BUTTON_STATES = {
  empty: { summary: { ...QUIET, count: 0 } },
  count: { summary: QUIET },
  one: { summary: { ...QUIET, count: 1 } },
  activity: { summary: { ...QUIET, acting: [REVIEWER, ACCESS], audible: true } },
  attention: { summary: { ...QUIET, acting: [ACCESS], waiting: [REVIEWER], audible: true } },
  dialog: { summary: { ...QUIET, acting: [ACCESS], needs: ["dialog", "file"] } },
  sound: { summary: { ...QUIET, audible: true } },
  many: { summary: { ...QUIET, count: 117 } },
  open: { summary: QUIET, open: true },
  unavailable: { summary: { ...QUIET, acting: [REVIEWER], unavailable: true } },
  unknown: { summary: { ...QUIET, count: null } },
} satisfies Record<string, SessionBrowserButtonFixture>;

function inMinutes(minutes: number): string {
  return new Date(Date.now() + minutes * 60_000).toISOString();
}

const staging: SessionSignIn = {
  tabId: "brw_staging",
  request: {
    id: "login-staging",
    sessionId: "sess-reviewer",
    agentName: REVIEWER,
    url: "https://staging.northstar.example/login",
    reason: "It compares the staging checkout with your branch.",
    expiresAt: inMinutes(14),
    outcome: "pending",
  },
};

const payments: SessionSignIn = {
  tabId: "brw_payments",
  request: {
    id: "login-payments",
    sessionId: "sess-accessibility",
    agentName: ACCESS,
    url: "https://sandbox.payments.example/login",
    reason: "It checks the hosted card fields with a keyboard.",
    expiresAt: inMinutes(9),
    outcome: "pending",
  },
};

function ended(
  outcome: SessionSignIn["request"]["outcome"],
  completedBy?: SessionSignIn["request"]["completedBy"]
): SessionSignIn {
  return { ...staging, request: { ...staging.request, outcome, completedBy } };
}

export const SESSION_SIGN_IN_STATES = {
  one: [staging],
  two: [staging, payments],
  expired: [ended("expired")],
  elsewhere: [ended("completed", "operator")],
  imported: [ended("completed", "import")],
  complete: [ended("completed")],
  closed: [ended("tab_closed")],
  ended: [ended("canceled"), payments],
} satisfies Record<string, readonly SessionSignIn[]>;

const PAGE_IMAGE = `<svg xmlns="http://www.w3.org/2000/svg" width="960" height="600" viewBox="0 0 960 600">
<rect width="960" height="600" fill="#f6f7f4"/><rect width="960" height="64" fill="#24312a"/>
<rect x="64" y="112" width="420" height="36" rx="6" fill="#24312a"/>
<rect x="64" y="184" width="420" height="56" rx="8" fill="#fff" stroke="#c9cfc6"/>
<rect x="64" y="256" width="420" height="56" rx="8" fill="#fff" stroke="#c9cfc6"/>
<rect x="64" y="352" width="420" height="56" rx="8" fill="#2f6b4a"/>
<rect x="560" y="112" width="336" height="296" rx="12" fill="#fff" stroke="#c9cfc6"/></svg>`;

export function browserPageImage(): Blob {
  return new Blob([PAGE_IMAGE], { type: "image/svg+xml" });
}

export interface SessionBrowserStepFixture {
  id: string;
  toolName: string;
  args?: Record<string, unknown>;
  title: string;
  url: string;
  link: BrowserStepLinkKind | null;
  image?: BrowserStepImageState["status"];
}

export const SESSION_BROWSER_STEPS: readonly SessionBrowserStepFixture[] = [
  {
    id: "open",
    toolName: "compozy__browser_open",
    title: "Radio Group · Northstar UI",
    url: "https://ui.northstar.example/radio-group",
    link: "show",
  },
  {
    id: "click",
    toolName: "compozy__browser_act",
    args: { action: "click" },
    title: "Radio Group · Northstar UI",
    url: "https://ui.northstar.example/radio-group",
    link: "show",
  },
  {
    id: "image",
    toolName: "compozy__browser_save_screenshot",
    title: "Checkout · Northstar",
    url: "http://localhost:3000/checkout",
    link: "show",
    image: "ready",
  },
  {
    id: "expired",
    toolName: "compozy__browser_save_screenshot",
    title: "Order confirmed · Northstar",
    url: "http://localhost:3000/orders/4100",
    link: "show",
    image: "expired",
  },
  {
    id: "closed",
    toolName: "compozy__browser_close",
    title: "Shipping zones · Northstar",
    url: "http://localhost:3000/settings/shipping",
    link: "reopen",
  },
  {
    id: "reopened",
    toolName: "compozy__browser_reopen",
    title: "",
    url: "http://localhost:3000/settings/shipping",
    link: "address",
  },
];
