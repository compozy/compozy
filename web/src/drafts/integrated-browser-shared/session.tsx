import { useState, type CSSProperties } from "react";
import {
  Button,
  Empty,
  Eyebrow,
  ListGroup,
  ListingRow,
  Popover,
  PopoverContent,
  PopoverTrigger,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  SearchInput,
  useTopbarSlot,
} from "@compozy/ui";
import {
  Bell,
  Globe,
  ImageIcon,
  Lock,
  MessagesSquare,
  MousePointerClick,
  ServerIcon,
  X,
} from "@compozy/ui/icons";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
} from "@/drafts/always-on-agents-shared/transcript";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import {
  servers,
  session,
  signIn,
  tabs,
  workspace,
} from "@/systems/browser/mocks/browser-fixtures";
import { ToastFrame } from "@/systems/os/components/attention-toast-frame";
import { OsWindowSurface } from "@/systems/os/components/os-window-surface";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";
import { PageImage } from "./checkout";
import type { Target } from "./annotation-model";
import { Desk } from "./desk";
import { visit, type Scene } from "./navigation";
import { BrowserWindow } from "./window";

export type AnnotationDraft = {
  target: string;
  comment: string;
  selected: Target[];
  style: CSSProperties;
  marks: number;
  missing: boolean;
  sent: boolean;
};

const example: AnnotationDraft = {
  target: session,
  comment: "Keep the total visible above the payment button on mobile.",
  selected: ["PayButton", "OrderTotal"],
  style: { borderRadius: "8px" },
  marks: 1,
  missing: false,
  sent: false,
};

const outcomes: Record<string, string> = {
  resolved: "You completed sign-in. Atlas can continue.",
  canceled: "You canceled sign-in. Atlas received the result.",
  expired: "The sign-in request expired after 15 minutes.",
  interrupted: "CompozyOS restarted and interrupted the sign-in request.",
};

function BrowserAnnotationChip({
  item,
  inspect,
  remove,
}: {
  item: AnnotationDraft;
  inspect: boolean;
  remove?: () => void;
}) {
  const title = item.selected.length
    ? `${item.selected.length} ${item.selected.length === 1 ? "element" : "elements"} · ${item.selected[0]}`
    : "Marked region";
  return (
    <div className="inline-flex max-w-full items-center rounded-md bg-surface-2 pr-1">
      <Popover defaultOpen={inspect}>
        <PopoverTrigger
          render={<Button variant="ghost" className="h-auto! gap-2 rounded-md py-1.5" />}
        >
          {item.missing ? (
            <MousePointerClick />
          ) : (
            <span className="w-12">
              <PageImage />
            </span>
          )}
          {title}
        </PopoverTrigger>
        <PopoverContent side="top" align="start" className="w-80 space-y-3 p-4">
          <Eyebrow>Browser annotation · {item.target}</Eyebrow>
          {!item.missing && <PageImage />}
          <p className="text-body font-medium">{item.selected.join(", ") || "Region"}</p>
          <p className="max-h-32 overflow-y-auto text-small-body break-words">{item.comment}</p>
          {item.marks > 0 && <p className="text-meta">Visual marks · {item.marks}</p>}
          {Object.entries(item.style).map(([name, value]) => (
            <p key={name} className="font-mono text-meta">
              {name} → {value}
            </p>
          ))}
          {item.missing && (
            <p className="text-meta text-muted-foreground">
              No image · Target outside the viewport
            </p>
          )}
        </PopoverContent>
      </Popover>
      {remove && (
        <Button size="icon-xs" variant="quiet" aria-label={"Remove " + title} onClick={remove}>
          <X />
        </Button>
      )}
    </div>
  );
}

function SessionRail({ pending }: { pending: boolean }) {
  const [search, setSearch] = useState("");
  return (
    <aside className="hidden w-72 shrink-0 flex-col gap-3 overflow-y-auto border-r border-line bg-sunken p-3 lg:flex">
      <SearchInput
        aria-label="Search sessions"
        placeholder="Search sessions"
        value={search}
        onChange={setSearch}
      />
      <Eyebrow className="pl-2">{workspace}</Eyebrow>
      {[session, "Order history", "Verify access"]
        .filter(name => name.toLowerCase().includes(search.toLowerCase()))
        .map(name => {
          const current = name === session;
          const row = {
            ...primarySessionFixture,
            id: name,
            name,
            agent_name: "atlas",
            branch: current ? "fix/checkout" : "orders",
            badge: current
              ? pending
                ? ("waiting-for-input" as const)
                : ("running" as const)
              : ("idle" as const),
          };
          return (
            <SessionListRowView
              key={name}
              session={row}
              current={current}
              runtime={boardRuntimeFixture(row)}
              sessionActions={sessionLifecycleActionsFixture()}
              preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
              testIdPrefix="browser"
              onSelect={() =>
                name === "Verify access"
                  ? visit("login")
                  : name === "Order history"
                    ? visit("tab", "remote")
                    : visit("session")
              }
            />
          );
        })}
    </aside>
  );
}

function LoginRequest({ captcha, viewer }: { captcha: boolean; viewer: boolean }) {
  return (
    <div className="space-y-3 p-2 text-body">
      <Eyebrow className="flex items-center gap-2 text-attn">
        <Lock className="size-4" />
        Needs you
      </Eyebrow>
      <div className="flex items-center gap-2">
        <AgentMark
          appearance={{ avatar: "generated", seed: "atlas" }}
          label="Atlas"
          size={28}
          state="needs-you"
        />
        <div>
          <p className="font-medium">Atlas needs you to sign in</p>
          <p className="text-meta text-muted-foreground">
            {workspace} · {session}
          </p>
        </div>
      </div>
      <p className="break-all text-muted-foreground">{signIn}</p>
      <p>
        {captcha
          ? "Human verification required. Complete the CAPTCHA to continue."
          : "Verify access to staging before I check the payment form."}
      </p>
      <p className="text-meta text-muted-foreground">Requested at 16:30 · Expires at 16:45</p>
      <div className="flex flex-wrap gap-2">
        <Button
          disabled={viewer}
          onClick={() => visit("tab", "login", captcha ? { captcha: "yes" } : {})}
        >
          Sign in in Browser
        </Button>
        <Button variant="ghost" disabled={viewer} onClick={() => visit("login", "canceled")}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function SessionHead({
  state,
  viewer,
  split,
  show,
}: Scene & { split: boolean; show: (url: string) => void }) {
  const ports =
    state === "no-server"
      ? []
      : servers.filter(server => server.session === session).slice(0, state === "single" ? 1 : 2);
  const [picker, setPicker] = useState(state === "ports");
  useTopbarSlot({
    leading: <WorkspaceBadge identity={{ kind: "project", name: workspace }} variant="chrome" />,
    actions: (
      <>
        <Button
          variant="quiet"
          size="sm"
          aria-pressed={split}
          aria-label="Open Browser split"
          onClick={() => show("")}
        >
          <Globe />
          Browser
        </Button>
        {!!ports.length && (
          <Popover open={picker} onOpenChange={setPicker}>
            <PopoverTrigger
              render={<Button variant="secondary" size="sm" aria-label="Dev servers" />}
            >
              <ServerIcon />
              {ports.length}
            </PopoverTrigger>
            <PopoverContent align="end" className="w-80 p-1">
              <ListGroup label="Dev servers">
                {ports.map(({ port, process, branch }) => (
                  <ListingRow key={port}>
                    <ListingRow.Icon>
                      <ServerIcon className="size-4" />
                    </ListingRow.Icon>
                    <ListingRow.Main>
                      <ListingRow.Title>
                        :{port} · {process}
                      </ListingRow.Title>
                      <ListingRow.Description>{branch}</ListingRow.Description>
                    </ListingRow.Main>
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={viewer}
                      onClick={() => {
                        setPicker(false);
                        show("http://localhost:" + port);
                      }}
                    >
                      Open
                    </Button>
                  </ListingRow>
                ))}
              </ListGroup>
            </PopoverContent>
          </Popover>
        )}
      </>
    ),
  });
  return null;
}

export function SessionScene({
  state,
  viewer,
  draft,
  desktop = false,
  attention = false,
}: Scene & { draft?: AnnotationDraft; desktop?: boolean; attention?: boolean }) {
  const pending = ["pending", "captcha", "attention"].includes(state);
  const [dismissed, setDismissed] = useState(false);
  const [bell, setBell] = useState(attention);
  const [split, setSplit] = useState<string | null>(
    state === "split" ? "http://localhost:5173/checkout" : null
  );
  const [messages, setMessages] = useState(
    state === "sent" ? [{ id: "sent", text: draft?.comment || example.comment }] : []
  );
  const [chips, setChips] = useState<AnnotationDraft[]>(
    state === "multiple"
      ? [example, { ...example, selected: ["OrderTitle"] }]
      : ["attached", "inspect", "missing"].includes(state)
        ? [draft ?? { ...example, missing: state === "missing" }]
        : []
  );
  const side = (
    <OsWindowSurface
      title={draft?.target ?? session}
      glyph={<MessagesSquare className="size-4" />}
      className="min-w-0"
    >
      <SessionHead
        state={state}
        viewer={viewer}
        split={split !== null}
        show={url => setSplit(!url && split !== null ? null : url)}
      />
      <div className="flex min-h-0 flex-1">
        {split === null && <SessionRail pending={pending} />}
        <div className="flex min-w-0 flex-1 flex-col">
          <TranscriptColumn>
            <UserTurn>Check the payment form on mobile. Keep the order total visible.</UserTurn>
            <div className="flex items-center gap-2 text-small-body font-medium">
              <AgentMark
                appearance={{ avatar: "generated", seed: "atlas" }}
                label="Atlas"
                size={24}
                state={pending ? "needs-you" : "idle"}
                quietIdle
              />
              Atlas
            </div>
            <AgentTurn>
              {pending
                ? "I need your help with the staging sign-in."
                : (outcomes[state] ??
                  (state === "no-server" || state === "idle"
                    ? "The checkout branch is ready for review."
                    : "The payment form is open. I found a spacing issue between the order total and the payment button."))}
            </AgentTurn>
            {pending && (
              <Button className="self-start" variant="secondary" onClick={() => setBell(true)}>
                <Lock />
                Review sign-in request
              </Button>
            )}
            {outcomes[state] && (
              <Button className="self-start" variant="secondary" onClick={() => visit("vault")}>
                Open Vault
              </Button>
            )}
            {["screenshot", "active", "split"].includes(state) && (
              <div className="max-w-sm space-y-2">
                <PageImage />
                <div className="flex flex-wrap items-center gap-2 text-meta text-muted-foreground">
                  <ImageIcon className="size-4" />
                  Checkout · 16:25
                  <Button
                    size="sm"
                    variant="secondary"
                    className="ml-auto"
                    onClick={() => visit("tab", "desktop")}
                  >
                    Open in Browser
                  </Button>
                </div>
              </div>
            )}
            {messages.map(message => (
              <UserTurn key={message.id}>{message.text}</UserTurn>
            ))}
          </TranscriptColumn>
          <DraftComposer
            disabled={viewer}
            placeholder="Send a message"
            onSend={text => {
              setMessages([...messages, { id: crypto.randomUUID(), text }]);
              setChips([]);
            }}
            above={
              <>
                <div className="flex flex-wrap gap-2 empty:hidden">
                  {chips.map(item => (
                    <BrowserAnnotationChip
                      key={item.selected.join()}
                      item={item}
                      inspect={state === "inspect"}
                      remove={
                        viewer ? undefined : () => setChips(chips.filter(other => other !== item))
                      }
                    />
                  ))}
                </div>
              </>
            }
          />
        </div>
      </div>
    </OsWindowSurface>
  );
  const count = desktop && state === "idle" ? 0 : tabs.length;
  return (
    <Desk
      active="session"
      pending={pending}
      count={count}
      palette={
        desktop && ["catalog", "search", "none"].includes(state)
          ? state === "catalog"
            ? ""
            : state === "search"
              ? "Browser"
              : "nonexistent"
          : undefined
      }
      wrapBell={trigger => (
        <Popover open={bell} onOpenChange={setBell}>
          <PopoverTrigger render={trigger} />
          <PopoverContent align="end" className="w-96 p-3">
            {pending ? (
              <LoginRequest captcha={state === "captcha"} viewer={viewer} />
            ) : (
              <Empty
                icon={Bell}
                size="compact"
                fill={false}
                title="All quiet"
                description="No unread notifications."
              />
            )}
          </PopoverContent>
        </Popover>
      )}
    >
      {!dismissed && chips.some(item => item.missing) && (
        <div role="status" className="absolute top-12 right-4 z-10 w-80 max-w-full">
          <ToastFrame
            mark={<ImageIcon className="size-4 shrink-0" />}
            testId="annotation-capture-failed"
            title="Annotation attached without an image"
            body="The target moved outside the viewport."
            meta={session}
            action={{ label: "Dismiss", onClick: () => setDismissed(true) }}
          />
        </div>
      )}
      {split === null ? (
        side
      ) : (
        <ResizablePanelGroup orientation="horizontal" className="min-w-0 flex-1">
          <ResizablePanel defaultSize="46%" minSize="25%" className="flex">
            {side}
          </ResizablePanel>
          <ResizableHandle aria-label="Resize browser split" />
          <ResizablePanel defaultSize="54%" minSize="25%" className="flex">
            <BrowserWindow
              key={split}
              split
              state={split ? "desktop" : "idle"}
              mode={split ? undefined : "start"}
              viewer={viewer}
              initialAddress={split}
              onClose={() => setSplit(null)}
            />
          </ResizablePanel>
        </ResizablePanelGroup>
      )}
    </Desk>
  );
}
