import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Button, Empty } from "@compozy/ui";
import { AppWindow, Globe, WifiOff, type LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser, type Browser } from "../browser-ux-shared/hooks/use-browser";
import { BACKGROUND, PAGES, type BrowserFixture, type Page } from "../browser-ux-shared/model";
import { useState } from "react";

export const meta = definePrototype({
  title: "Page area",
  spec: "browser-ux",
  surface: "S3",
  route: "/browser/$tabId",
  roles: ["operator", "viewer"],
  states: [
    { id: "waking", label: "A tab wakes when you select it" },
    { id: "wake-failed", label: "The page did not load on wake" },
    { id: "elsewhere", label: "The page is in another window" },
    { id: "closed", label: "Link to a tab that you closed" },
    { id: "closed-agent", label: "Link to a tab that an agent closed" },
    { id: "gone", label: "The tab cannot return" },
    { id: "limit", label: "Too many pages are awake" },
  ],
});

interface View {
  icon: LucideIcon;
  title: string;
  description: string;
  action?: string;
}

const VIEWS: Record<string, View> = {
  "wake-failed": {
    icon: WifiOff,
    title: "This page could not load",
    description: "The server refused the connection. Check that the dev server on port 5173 runs.",
    action: "Retry",
  },
  elsewhere: {
    icon: AppWindow,
    title: "This page is in another window",
    description: "A page can show in one window at a time. It moves here and keeps its state.",
    action: "Show here",
  },
  closed: {
    icon: Globe,
    title: "You closed this tab",
    description: "Order confirmed · Northstar, 4 minutes ago.",
    action: "Reopen",
  },
  "closed-agent": {
    icon: Globe,
    title: "Checkout reviewer closed this tab",
    description: "Order confirmed · Northstar, 12 minutes ago.",
    action: "Reopen",
  },
  gone: {
    icon: Globe,
    title: "This tab cannot return",
    description: "Its browser profile was deleted. The address is still in the journal.",
  },
  limit: {
    icon: Globe,
    title: "Too many pages are awake",
    description: "32 pages are in use now. Close one, or wait until an agent finishes.",
    action: "Retry",
  },
};

const target: Page = { ...PAGES.confirm };

function fixture(state: string): BrowserFixture {
  const linked = state.startsWith("closed") || state === "gone";
  const pages = BACKGROUND.pages.filter(page => !linked || page.id !== target.id);
  if (state === "waking")
    return {
      ...BACKGROUND,
      pages: pages.map(page => (page.id === target.id ? { ...page, loading: true } : page)),
      activeId: target.id,
    };
  return { ...BACKGROUND, pages, activeId: linked ? "" : target.id };
}

function PageStateView({ view, onAction }: { view: View; onAction: () => void }): ReactNode {
  return (
    <Empty
      className="size-full bg-canvas"
      icon={view.icon}
      title={view.title}
      description={view.description}
      action={view.action ? <Button onClick={onAction}>{view.action}</Button> : undefined}
    />
  );
}

function PageArea({ state, viewer }: { state: string; viewer: boolean }) {
  const browser: Browser = useBrowser(fixture(state), [target]);
  const [view, setView] = useState<View | undefined>(VIEWS[state]);
  const shown = view && (!browser.activeId || browser.activeId === target.id) ? view : undefined;
  return (
    <BrowserScene
      browser={browser}
      readOnly={viewer}
      toolbarProps={shown ? { active: false } : undefined}
    >
      {shown ? (
        <PageStateView
          view={shown}
          onAction={() => {
            setView(undefined);
            if (!browser.active) browser.reopen(target.id);
          }}
        />
      ) : undefined}
    </BrowserScene>
  );
}

export default function Prototype({ state, role }: PrototypeProps) {
  return <PageArea key={state + role} state={state} viewer={role === "viewer"} />;
}
