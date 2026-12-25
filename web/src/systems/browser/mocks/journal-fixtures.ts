import { checkout, origin, secretRef, session } from "./browser-fixtures";

export const closedUrl = origin + "/checkout";
export const entries = [
  {
    at: "15:08",
    kind: "navigate",
    who: "Atlas",
    summary: "Opened staging checkout",
    url: closedUrl,
  },
  {
    at: "15:09",
    kind: "login_request",
    who: "Atlas",
    summary: "Requested access to staging",
    url: closedUrl,
  },
  {
    at: "15:10",
    kind: "control_change",
    who: "You",
    summary: "Took control to sign in",
    url: closedUrl,
  },
  { at: "15:11", kind: "act", who: "You", summary: "Confirmed team access", url: closedUrl },
  {
    at: "15:12",
    kind: "snapshot",
    who: "Atlas",
    summary: "Saved the checkout screenshot",
    url: closedUrl,
  },
  { at: "16:21", kind: "navigate", who: "Atlas", summary: "Opened checkout", url: checkout },
  {
    at: "16:22",
    kind: "error",
    who: "Atlas",
    summary: "GET /api/shipping · 503 Service unavailable",
    url: checkout,
  },
  { at: "16:24", kind: "control_change", who: "You", summary: "Took control", url: checkout },
  { at: "16:25", kind: "snapshot", who: "You", summary: "Saved the payment form", url: checkout },
  {
    at: "16:40",
    kind: "act",
    who: "Atlas",
    summary: "Filled " + secretRef,
    url: origin + "/login",
  },
].map(event => ({
  ...event,
  session: event.url === origin + "/login" ? "Verify access" : session,
}));

export const logs = [
  { kind: "Console", level: "Info", text: "Checkout mounted · cart 4182", time: "16:21:15" },
  { kind: "Network", level: "200", text: "GET /api/cart · 42 ms", time: "16:21:15" },
  { kind: "Console", level: "Warning", text: "Shipping rate missing. Retrying.", time: "16:21:17" },
  { kind: "Network", level: "503", text: "GET /api/shipping · 865 ms", time: "16:22:00" },
  {
    kind: "Console",
    level: "Error",
    text: "Shipping request failed · token [redacted]",
    time: "16:22:01",
  },
  { kind: "Network", level: "200", text: "GET /api/shipping · 67 ms", time: "16:22:03" },
];
