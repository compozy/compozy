import type { BrowserChromeBarProps } from "../components/browser-chrome-bar";
import type { BrowserChipProps } from "../hooks/use-browser-control-state";
import type { BrowserDownloadRow } from "../lib/browser-download";
import type { AddressSources } from "../lib/browser-address-suggestions";
import { goneTabText, tabLimitText } from "../lib/browser-page-status";
import { checkout } from "./browser-fixtures";

const noop = () => {};
export const windowChrome: BrowserChromeBarProps = {
  url: checkout,
  desktop: false,
  canUseDesktop: true,
  protectedPage: false,
  remote: false,
  viewer: false,
  locked: false,
  loading: false,
  active: true,
  drawer: false,
  device: false,
  annotating: false,
  devtools: false,
  zoom: 100,
  appearance: "System",
  back: noop,
  forward: noop,
  navigate: noop,
  reload: noop,
  stop: noop,
  more: noop,
  setZoom: noop,
  setAppearance: noop,
  onClose: noop,
};

export const addressFixtures: AddressSources = {
  tabs: [
    {
      id: "brw_contrast",
      title: "Contrast (Minimum) · WCAG 2.2",
      url: "https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum",
      session: "Accessibility reviewer",
    },
    {
      id: "brw_mail",
      title: "Mailpit",
      url: "http://localhost:8025/",
      asleep: true,
    },
  ],
  servers: [{ title: "storefront", url: "http://localhost:5173/", project: "storefront" }],
  recent: [
    { title: "Contrast checker", url: "https://webaim.org/resources/contrastchecker/" },
    { title: "Checkout · Northstar", url: "https://staging.northstar.example/checkout" },
  ],
};
export const popupFixtures = [
  { id: "pay", url: "https://pay.example/start" },
  { id: "help", url: "https://help.example/chat" },
];
export const downloadFixtures = [
  { id: "receipt", name: "Order receipt.pdf", size: 68493 },
  { id: "items", name: "Items.csv", size: 827 },
];
export const downloadStates: Record<string, readonly BrowserDownloadRow[]> = {
  progress: [
    {
      id: "archive",
      name: "northstar-assets.zip",
      size: 25165824,
      received: 15602811,
      status: "progress",
    },
    { id: "catalog", name: "catalog.csv", size: 3250586, status: "progress", transfer: true },
    { id: "receipt", name: "receipt-4102.pdf", size: 43008, status: "done" },
  ],
  done: [{ id: "receipt", name: "receipt-4102.pdf", size: 43008, status: "done" }],
  failed: [
    {
      id: "archive",
      name: "northstar-assets.zip",
      status: "failed",
      error: "Not enough disk space",
    },
  ],
  agent: [
    { id: "report", name: "axe-report.json", size: 43008, agent: "Accessibility reviewer" },
    { id: "export", name: "orders-2026-12.csv", size: 3250586 },
  ],
};
export const stripFixtures = {
  login: { state: "login", host: "shop.example", detail: "Confirm your email." },
  devtools: { state: "devtools" },
} as const;
const reviewer = "Checkout reviewer";
export const chipFixtures = {
  agent: { state: "agent", agent: reviewer, onAction: noop },
  passive: { state: "agent", agent: reviewer, passive: true, onAction: noop },
  you: { state: "you", agent: reviewer, onAction: noop },
  waiting: { state: "you", agent: reviewer, waiting: [reviewer], onAction: noop },
  transfer: { state: "transfer", agent: reviewer },
  viewer: { state: "viewer", agent: reviewer },
  "other-person": { state: "viewer", agent: reviewer, otherPerson: true },
} satisfies Record<string, BrowserChipProps>;
export const noticeFixtures = {
  popup: {
    text: "This page wants to open a new tab at shop.example",
    label: "Allow",
    dismissLabel: "Block",
  },
  streamed: {
    text: "The desktop app was unavailable when this tab opened. The page is streamed.",
    label: "Use this computer",
  },
  reconnecting: { text: "Reconnecting…" },
  error: { text: "Could not refresh this tab.", label: "Retry" },
  command: { text: "The page did not answer in time." },
  leave: { text: "You can leave now. Repeat your last action on the page." },
};
export const closeFailures = ["Order confirmed · Northstar", "Checkout · Northstar"];
const localCertificate = {
  subject: "localhost",
  issuer: "localhost",
  expires_at: "2027-12-01T00:00:00Z",
  fingerprint:
    "9F:86:D0:81:88:4C:7D:65:9A:2F:EA:A0:C5:5A:D0:15:A3:BF:4F:1B:2B:0B:82:2C:D1:5D:6C:15:B0:F0:0A:08",
  trustable: true,
  challenge_id: "crt_local",
};
export const viewportFixtures = {
  dormant: { state: "dormant", onRetry: noop, onBrowser: noop },
  closed: {
    state: "closed",
    description: "The agent closed this tab.",
    onRetry: noop,
    onBrowser: noop,
  },
  failed: { state: "failed", loadCode: "net::ERR_CONNECTION_REFUSED", onRetry: noop },
  "not-found": { state: "failed", loadCode: "net::ERR_NAME_NOT_RESOLVED", onRetry: noop },
  offline: { state: "failed", loadCode: "net::ERR_INTERNET_DISCONNECTED", onRetry: noop },
  timeout: { state: "failed", loadCode: "net::ERR_TIMED_OUT", onRetry: noop },
  blocked: { state: "failed", loadCode: "net::ERR_BLOCKED_BY_CLIENT", onBack: noop },
  other: { state: "failed", loadCode: "load_failed", onRetry: noop },
  waiting: { state: "waiting", address: "localhost:3000", onStop: noop },
  "waiting-viewer": { state: "waiting", address: "localhost:3000" },
  certificate: {
    state: "failed",
    loadCode: "net::ERR_CERT_AUTHORITY_INVALID",
    onBack: noop,
    certificate: { certificate: localCertificate, onTrust: noop },
  },
  "certificate-pending": {
    state: "failed",
    loadCode: "net::ERR_CERT_AUTHORITY_INVALID",
    onBack: noop,
    certificate: { certificate: localCertificate, onTrust: noop, pending: true },
  },
  "certificate-changed": {
    state: "failed",
    loadCode: "net::ERR_CERT_AUTHORITY_INVALID",
    onBack: noop,
    certificate: {
      certificate: localCertificate,
      onTrust: noop,
      error: "The page changed. Review its certificate again.",
    },
  },
  "certificate-remote": {
    state: "failed",
    loadCode: "net::ERR_CERT_COMMON_NAME_INVALID",
    onBack: noop,
    certificate: {
      certificate: {
        ...localCertificate,
        subject: "staging.northstar.example",
        issuer: "Northstar Internal CA",
        trustable: false,
      },
      onThisComputer: noop,
    },
  },
  "certificate-viewer": {
    state: "failed",
    loadCode: "net::ERR_CERT_AUTHORITY_INVALID",
    certificate: { certificate: localCertificate },
  },
  unavailable: {
    state: "unavailable",
    description: "The computer is offline.",
    onRetry: noop,
    onBrowser: noop,
  },
  protected: { state: "protected" },
  connecting: { state: "connecting" },
  waking: { state: "waking" },
  elsewhere: { state: "elsewhere", onRetry: noop },
  "closed-operator": {
    state: "closed",
    title: "You closed this tab",
    description: "Order confirmed · Northstar, 4 minutes ago.",
    onRetry: noop,
  },
  "closed-agent": {
    state: "closed",
    title: "Checkout reviewer closed this tab",
    description: "Order confirmed · Northstar, 12 minutes ago.",
    onRetry: noop,
  },
  gone: { state: "gone", description: goneTabText("profile_cleared", "en") },
  limit: {
    state: "limit",
    description: tabLimitText({ awake: 32, limit: 32 }, "en"),
    onRetry: noop,
  },
} as const;
export const fixtureAction = noop;

export const promptFixtures = {
  profile: "Shop",
  count: 3,
  host: "shop.example",
  dialog: {
    dialog_id: "dialog-1",
    document_gen: 5,
    type: "prompt",
    message: "What name should appear on the receipt?",
    default_prompt: "Jordan",
  },
  auth: {
    dialog_id: "dialog-2",
    document_gen: 5,
    type: "http_auth",
    message: "Sign in to your account.",
    default_prompt: "",
  },
  chooser: {
    chooser_id: "chooser-1",
    document_gen: 5,
    multiple: true,
    accept: ["image/*", ".pdf"],
  },
  menu: {
    type: "select_menu" as const,
    x: 180,
    y: 120,
    selector: "#delivery",
    options: [
      { label: "Standard", selected: true },
      { label: "Express" },
      { label: "Pickup", disabled: true },
    ],
  },
  viewport: { mode: "fill", width: 800, height: 600 },
};
