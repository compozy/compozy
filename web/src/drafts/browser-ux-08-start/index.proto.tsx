import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { StartLink } from "@/systems/browser/components/browser-start-page";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import {
  BACKGROUND,
  EMPTY,
  PAGES,
  type BrowserFixture,
  type Page,
} from "../browser-ux-shared/model";
import { StartPage } from "./start-page";

export const meta = definePrototype({
  title: "Start",
  spec: "browser-ux",
  surface: "S2",
  route: "/browser",
  roles: ["operator", "viewer"],
  states: [
    { id: "groups", label: "Needs you, then the groups of the strip" },
    { id: "empty", label: "Empty Browser" },
    { id: "servers", label: "Empty session Browser with dev servers" },
    { id: "close-failed", label: "Close all · Two tabs stay" },
    { id: "read-only", label: "All profiles · Read-only" },
  ],
});

const START: Page = { id: "start", title: "New tab", url: "", site: "start" };

const SERVERS: readonly StartLink[] = [
  { title: "checkout-web", url: "http://localhost:5173", detail: "Vite" },
  { title: "payment-ui", url: "http://localhost:6006", detail: "Storybook" },
];

const RECENT: readonly StartLink[] = [
  { title: "Order confirmation", url: "http://localhost:5173/confirmation", detail: "12 min ago" },
  { title: "Testing · Stripe Docs", url: "https://docs.stripe.com/testing", detail: "1 h ago" },
];

const FULL: BrowserFixture = {
  ...BACKGROUND,
  pages: [
    START,
    ...BACKGROUND.pages.map(page => (page.id === "confirm" ? { ...page, asleep: true } : page)),
    { ...PAGES.staging, needsYou: true },
  ],
  activeId: START.id,
};

const BLANK: BrowserFixture = { ...EMPTY, pages: [START], activeId: START.id };

const STUCK = ["story", "stripe"];

function fixture(state: string): BrowserFixture {
  if (state === "empty" || state === "servers") return BLANK;
  if (state === "close-failed")
    return { ...FULL, pages: FULL.pages.filter(page => page === START || STUCK.includes(page.id)) };
  return FULL;
}

function Start({ state, viewer }: { state: string; viewer: boolean }) {
  const browser = useBrowser(fixture(state));
  const readOnly = viewer || state === "read-only";
  const waiting = browser.pages.filter(page => page.needsYou).length;
  const blank = browser.active?.site === "start" || !browser.active;
  return (
    <BrowserScene
      browser={browser}
      project={state === "empty"}
      readOnly={readOnly}
      signIns={waiting}
    >
      {blank ? (
        <StartPage
          browser={browser}
          servers={state === "empty" ? [] : SERVERS}
          recent={state === "empty" || state === "servers" ? [] : RECENT}
          readOnly={readOnly}
          stuck={STUCK}
          failed={state === "close-failed" ? STUCK.length : 0}
        />
      ) : undefined}
    </BrowserScene>
  );
}

export default function Prototype({ state, role }: PrototypeProps) {
  return <Start key={state + role} state={state} viewer={role === "viewer"} />;
}
