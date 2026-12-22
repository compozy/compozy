import { MessagesSquare } from "@compozy/ui/icons";
import { useState } from "react";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  StateGlyph,
  useTopbarSlot,
} from "@compozy/ui";

import { OS_COMPACT_BREAKPOINT } from "@/systems/os/lib/os-types";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SubagentCard } from "@/systems/session/components/subagents/subagent-card";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import { BrowserStepRow, type BrowserStep } from "../browser-ux-shared/browser-steps";
import { BrowserToggle } from "../browser-ux-shared/browser-toggle";
import { BrowserWindow } from "../browser-ux-shared/browser-window";
import { useBrowser, type Browser } from "../browser-ux-shared/hooks/use-browser";
import { PROJECT, SESSION } from "../browser-ux-shared/model";
import { Shell, type ShellTab } from "../browser-ux-shared/shell";
import { SignInCard, type SignInRequest } from "../browser-ux-shared/sign-in-card";
import { CONFIG, STEPS, subagentsFor, type SessionConfig } from "./fixtures";

const OTHER_SESSION = "Fix order history paging";

function SessionHead({
  browser,
  config,
  split,
  onToggle,
}: {
  browser: Browser;
  config: SessionConfig;
  split: boolean;
  onToggle: () => void;
}) {
  const [rail, setRail] = useState(false);
  const here = !config.elsewhere;
  useTopbarSlot({
    start: <SessionPanelToggle panel="sidebar" open={rail} onToggle={() => setRail(!rail)} />,
    leading: <WorkspaceBadge identity={{ kind: "project", name: PROJECT }} variant="chrome" />,
    glyph: <StateGlyph size="sm" state={config.finished || config.quiet ? "done" : "running"} />,
    glyphPresentation: "state",
    actions: (
      <>
        <SessionPanelToggle panel="review" open={false} onToggle={() => undefined} />
        <BrowserToggle
          pages={here ? browser.pages : []}
          groups={browser.groups}
          open={split}
          unavailable={config.unavailable}
          onToggle={onToggle}
        />
      </>
    ),
  });
  return null;
}

function Conversation({
  config,
  onLink,
}: {
  config: SessionConfig;
  onLink: (step: BrowserStep) => void;
}) {
  if (config.elsewhere)
    return (
      <TranscriptColumn>
        <UserTurn>The second page of the order history shows the same rows again.</UserTurn>
        <AgentTurn>
          The query sorts by date only, so orders from the same day can move between pages. I am
          adding the order number to the sort.
        </AgentTurn>
        <WorkingLine who="Atlas" />
      </TranscriptColumn>
    );
  return (
    <TranscriptColumn>
      <UserTurn>Check the payment form on mobile. Keep the order total visible.</UserTurn>
      {config.thread === "steps" ? (
        <>
          <AgentTurn>I checked the form in the Browser at phone width.</AgentTurn>
          <div>
            {STEPS.map(step => (
              <BrowserStepRow key={step.id} step={step} onLink={onLink} />
            ))}
          </div>
        </>
      ) : config.quiet ? (
        <AgentTurn>
          The total now stays above the payment button at 390 px. I did not open a page for this
          change.
        </AgentTurn>
      ) : (
        <>
          <AgentTurn>
            I am fixing the spacing now. Two reviewers check the form and its accessibility in the
            Browser of this session.
          </AgentTurn>
          <div className="space-y-1.5">
            {subagentsFor(config).map(item => (
              <SubagentCard key={item.id} subagent={item} onOpen={() => undefined} />
            ))}
          </div>
          <div>
            {STEPS.slice(0, 1).map(step => (
              <BrowserStepRow key={step.id} step={step} onLink={onLink} />
            ))}
          </div>
          {config.finished ? (
            <AgentTurn>
              Both reviews are done. The total stays visible on mobile. I will raise the contrast of
              the error text next.
            </AgentTurn>
          ) : (
            <WorkingLine who="Atlas" />
          )}
        </>
      )}
    </TranscriptColumn>
  );
}

function Writing({ text }: { text: string }) {
  return (
    <>
      {text}
      <span
        aria-hidden="true"
        className="ml-px inline-block h-4.5 w-px animate-pulse bg-fg align-text-bottom motion-reduce:animate-none"
      />
    </>
  );
}

function shellTabs(config: SessionConfig, split: boolean): ShellTab[] {
  const attention = Boolean(config.requests) && !config.outcome;
  const checkout: ShellTab = {
    id: "checkout",
    windows: [
      {
        id: "win-checkout",
        app: "session",
        title: SESSION,
        provider: "claude",
        signal: attention ? "attention" : config.finished || config.quiet ? undefined : "running",
      },
      ...(split ? [{ id: "win-browser", app: "browser" as const, title: "Browser" }] : []),
    ],
  };
  return [
    checkout,
    {
      id: "orders",
      windows: [
        {
          id: "win-orders",
          app: "session",
          title: OTHER_SESSION,
          provider: "claude",
          signal: config.elsewhere ? "running" : undefined,
        },
      ],
    },
  ];
}

export function SessionScene({ state, viewer }: { state: string; viewer: boolean }) {
  const config = CONFIG[state] ?? CONFIG.background!;
  const browser = useBrowser(config.browser);
  const [split, setSplit] = useState(Boolean(config.split));
  const compact = useMediaQuery(`(max-width: ${OS_COMPACT_BREAKPOINT - 0.02}px)`);
  const [requests, setRequests] = useState<readonly SignInRequest[]>(config.requests ?? []);
  const settle = (request: SignInRequest) =>
    setRequests(requests.filter(item => item.id !== request.id));
  const show = (id: string) => {
    if (browser.pages.some(page => page.id === id)) browser.select(id);
    setSplit(true);
  };
  const openLink = (step: BrowserStep) => {
    if (step.link === "reopen") {
      browser.open({ title: step.page.title, url: step.page.url, site: step.page.site });
      setSplit(true);
    } else show(step.page.id);
  };

  const session = (
    <OsWindowSurface
      title={config.elsewhere ? OTHER_SESSION : SESSION}
      glyph={<MessagesSquare className="size-4" />}
      className="min-w-0"
      onClose={() => undefined}
    >
      <SessionHead
        browser={browser}
        config={config}
        split={split}
        onToggle={() => setSplit(!split)}
      />
      <Conversation config={config} onLink={openLink} />
      <DraftComposer
        disabled={viewer}
        placeholder={viewer ? "Read-only session" : "Send a message"}
        above={
          requests.length > 0 ? (
            <div className="space-y-2">
              {requests.map(request => (
                <SignInCard
                  key={request.id}
                  request={request}
                  outcome={config.outcome}
                  readOnly={viewer}
                  onOpen={() => show(request.page.id)}
                  onDecline={() => settle(request)}
                />
              ))}
            </div>
          ) : undefined
        }
      >
        {config.writing ? <Writing text={config.writing} /> : undefined}
      </DraftComposer>
    </OsWindowSurface>
  );

  const beside = (
    <BrowserWindow browser={browser} split readOnly={viewer} onClose={() => setSplit(false)} />
  );

  return (
    <Shell
      app="session"
      tabs={shellTabs(config, split)}
      activeTabId={config.elsewhere ? "orders" : "checkout"}
      pageCount={browser.pages.length}
      signIns={config.outcome ? 0 : requests.length}
    >
      {split && compact ? (
        beside
      ) : split ? (
        <ResizablePanelGroup orientation="horizontal" className="min-w-0 flex-1">
          <ResizablePanel defaultSize="42%" minSize="25%" className="flex">
            {session}
          </ResizablePanel>
          <ResizableHandle aria-label="Resize the Browser" />
          <ResizablePanel defaultSize="58%" minSize="30%" className="flex">
            {beside}
          </ResizablePanel>
        </ResizablePanelGroup>
      ) : (
        session
      )}
    </Shell>
  );
}
