import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";
import { Button } from "@compozy/ui";
import { AgentBrowserCursor } from "@/systems/browser/components/agent-browser-cursor";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { ControlStrip, type Control } from "../browser-ux-shared/control-strip";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import { BACKGROUND, GROUPS, PAGES, hostOf, type Page } from "../browser-ux-shared/model";

export const meta = definePrototype({
  title: "Who has control",
  spec: "browser-ux",
  surface: "S4",
  route: "/browser/$tabId",
  roles: ["operator", "viewer"],
  states: [
    { id: "agent", label: "An agent uses the page" },
    { id: "blocked", label: "You click while an agent uses the page" },
    { id: "you-waiting", label: "You have control · The agent waits" },
    { id: "you", label: "You have control · No agent waits" },
    { id: "none", label: "Your page · No strip" },
    { id: "sign-in", label: "A subagent needs you to sign in" },
  ],
});

const INITIAL: Record<string, Control> = {
  agent: "agent",
  blocked: "agent",
  "you-waiting": "you-waiting",
  you: "you",
  none: "none",
  "sign-in": "sign-in",
};

/** The layer that stops input while an agent uses the page. A click explains itself in place. */
function AgentLayer({ asked, onTake }: { asked: boolean; onTake: () => void }) {
  const [point, setPoint] = useState(asked ? { x: 360, y: 250 } : null);
  return (
    <div className="absolute inset-0">
      <button
        type="button"
        aria-label={`${GROUPS.checkout.name} uses this page. Show how to take control.`}
        className="absolute inset-0 cursor-not-allowed"
        onClick={event => {
          const box = event.currentTarget.getBoundingClientRect();
          setPoint({
            x: Math.min(event.clientX - box.left, box.width - 330),
            y: Math.min(event.clientY - box.top, box.height - 60),
          });
        }}
      />
      <AgentBrowserCursor
        label={GROUPS.checkout.name}
        point={{ x: 660, y: 330 }}
        viewport={{ width: 1000, height: 560 } as never}
      />
      {point ? (
        <div
          role="status"
          className="absolute z-20 flex items-center gap-3 rounded-lg bg-elevated py-2 pr-2 pl-3 text-small-body shadow-pop"
          style={{ left: point.x, top: point.y }}
        >
          {GROUPS.checkout.name} uses this page.
          <Button type="button" size="sm" onClick={onTake}>
            Take control
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function ControlScene({ state, viewer }: { state: string; viewer: boolean }) {
  const signIn = state === "sign-in";
  const active: Page = signIn
    ? { ...PAGES.staging, needsYou: true }
    : { ...PAGES.confirm, title: "Checkout · Northstar", url: PAGES.mine.url };
  const own = state === "none";
  const pages = BACKGROUND.pages.map(page =>
    page.id === "confirm" ? { ...active, acting: state === "agent" || state === "blocked" } : page
  );
  const browser = useBrowser({ ...BACKGROUND, pages, activeId: own ? "mine" : active.id });
  const [chosen, setChosen] = useState<Control>(INITIAL[state] ?? "agent");
  const onPage = browser.activeId === active.id;
  const control: Control = !onPage ? "none" : viewer && !own ? "view-only" : chosen;
  const change = (next: Control) => {
    setChosen(next);
    browser.patch(active.id, { acting: next === "agent", needsYou: false });
  };
  return (
    <BrowserScene
      browser={browser}
      readOnly={viewer}
      signIns={signIn && chosen === "sign-in" ? 1 : 0}
      toolbarProps={{ locked: viewer || control === "agent" }}
      notices={
        <ControlStrip
          control={control}
          agent={GROUPS.checkout.name}
          host={hostOf(active.url)}
          onTake={() => change("you-waiting")}
          onReturn={() => change("agent")}
          onDone={() => change("agent")}
          onDecline={() => change("agent")}
        />
      }
      overlay={
        control === "agent" ? (
          <AgentLayer asked={state === "blocked"} onTake={() => change("you-waiting")} />
        ) : undefined
      }
    />
  );
}

export default function Prototype({ state, role }: PrototypeProps) {
  return <ControlScene key={state + role} state={state} viewer={role === "viewer"} />;
}
