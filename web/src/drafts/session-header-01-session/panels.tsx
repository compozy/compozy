import { useState } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuCheckboxItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  Eyebrow,
  FileTree,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { ArrowLeft, Copy, Puzzle } from "@compozy/ui/icons";
import { PanelIcon } from "@/systems/session-panels/components/panel-icon";
import { ComputerChip } from "@/systems/computers/components/computer-chip";
import { SessionSidePanelBody } from "@/systems/session/components/side-chat/session-side-panel-body";
import { copySessionText } from "@/systems/session/lib/session-copy";
import { SessionOriginPill } from "@/systems/session/components/session-origin-pill";
import { DraftComposer, TranscriptColumn, UserTurn } from "../session-labels-shared/transcript";
import type { HeaderProps } from "./header";
import { WorkLink } from "./work-menu";
import { showInlineWork } from "./header-state";
import {
  extensionPanels,
  worktreeBlocked,
  type Example,
  type ExampleMessage,
} from "@/systems/session/mocks/session-header-fixtures";

export const DRAWER_BREAKPOINT = 1160;

export function ExtensionPanels({ options }: { options: HeaderProps }) {
  const { active, panel, reveal, update } = options;
  const [open, setOpen] = useState(false);
  const panels = active.panels;
  if (!panels?.length) return null;
  const attention = panels.some(item => item.needsReview);
  const selected = panels.some(item => item.name === panel);
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <Tooltip disabled={open}>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label="Extension panels"
                  aria-description={attention ? "A panel needs attention" : undefined}
                  aria-pressed={selected}
                  className="relative data-popup-open:bg-surface-2"
                />
              }
            />
          }
        >
          <Puzzle className="size-3.5" />
          {attention && (
            <span
              aria-hidden
              className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-attn"
            />
          )}
        </TooltipTrigger>
        <TooltipContent side="bottom">Extension panels</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end" className="w-60" aria-label="Extension panels">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Extension panels</DropdownMenuLabel>
          {panels.map(item => (
            <DropdownMenuCheckboxItem
              key={item.name}
              disabled={item.unavailable || active.computerOffline}
              checked={panel === item.name}
              closeOnClick
              onCheckedChange={checked => {
                if (item.needsReview) {
                  update({
                    panels: panels.map(p =>
                      p.name === item.name ? { ...p, needsReview: false } : p
                    ),
                  });
                }
                reveal(checked ? item.name : null);
              }}
            >
              <PanelIcon token={extensionPanels[item.name].icon} className="text-subtle" />
              {item.name}
              {item.unavailable || active.computerOffline ? (
                <span className="ml-auto text-muted-foreground">Unavailable</span>
              ) : item.needsReview ? (
                <StateGlyph
                  state="attention"
                  size="sm"
                  label="Needs attention"
                  className="ml-auto"
                />
              ) : null}
            </DropdownMenuCheckboxItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function SessionDetails({ options }: { options: HeaderProps }) {
  const { active, computer, reconnect, origin, select } = options;

  const branch = active.branch;
  const showPr =
    !showInlineWork(options) &&
    !worktreeBlocked(active) &&
    Boolean(active.branch || active.id === "linked");
  return (
    <div className="flex min-h-0 flex-col divide-y divide-line overflow-y-auto text-small-body">
      <section className="flex flex-col gap-3 px-4 py-4">
        <p className="text-body font-medium wrap-anywhere">{active.title}</p>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-3">
          <dt className="text-muted-foreground">{active.userScope ? "Scope" : "Project"}</dt>
          <dd className="wrap-anywhere">{active.project}</dd>
          <dt className="text-muted-foreground">Agent</dt>
          <dd className="flex flex-col gap-0.5">
            {active.agent}
            {origin && (
              <div className="flex min-w-0">
                <SessionOriginPill origin={origin} onOpenSource={select} />
              </div>
            )}
          </dd>
          <dt className="text-muted-foreground">Computer</dt>
          <dd>
            {active.isLocal ? (
              "This computer"
            ) : (
              <ComputerChip computer={computer} onReconnect={reconnect} />
            )}
          </dd>
        </dl>
      </section>
      {(branch || showPr) && (
        <section className="flex flex-col items-start gap-3 px-4 py-4">
          {showPr && (
            <>
              <Eyebrow>Linked work</Eyebrow>
              <WorkLink options={options} />
            </>
          )}
          {branch && (
            <div className="flex w-full items-center gap-2">
              <div className="min-w-0 flex-1">
                <p className="mb-1 text-muted-foreground">Worktree</p>
                <span className="font-mono text-meta wrap-anywhere">{branch}</span>
              </div>
              <Button
                variant="quiet"
                size="icon-sm"
                aria-label="Copy branch name"
                onClick={() => void copySessionText(branch, "Branch name")}
              >
                <Copy />
              </Button>
            </div>
          )}
        </section>
      )}

      <Recovery options={options} />
    </div>
  );
}

function SideChats({ options }: { options: HeaderProps }) {
  const chats = options.active.sideChats ?? [];
  const [thread, setThread] = useState<number | null>(chats.length ? null : 0);
  if (thread === null)
    return (
      <div className="flex flex-col items-start gap-2 p-3">
        {chats.map((messages, i) => (
          <Button
            key={messages[0]?.id}
            className="max-w-full"
            variant="quiet"
            size="sm"
            onClick={() => setThread(i)}
          >
            <span className="truncate">{messages[0]?.text}</span>
          </Button>
        ))}
        <Button variant="outline" size="sm" onClick={() => setThread(chats.length)}>
          New side chat
        </Button>
      </div>
    );
  return (
    <>
      {chats.length > 0 && (
        <Button
          className="self-start m-2"
          size="xs"
          variant="quiet"
          onClick={() => setThread(null)}
        >
          <ArrowLeft />
          Side chats
        </Button>
      )}
      <SideChat
        key={thread}
        messages={chats[thread] ?? []}
        onSend={messages => {
          const next = chats.slice();
          next[thread] = messages;
          options.update({ sideChats: next });
        }}
      />
    </>
  );
}

function SideChat({
  messages,
  onSend,
}: {
  messages: ExampleMessage[];
  onSend: (items: ExampleMessage[]) => void;
}) {
  const [draft, setDraft] = useState("");
  const send = (message: string) =>
    onSend([...messages, { id: crypto.randomUUID(), text: message }]);
  return (
    <SessionSidePanelBody
      state={
        messages.length === 0
          ? { kind: "new", draft, onDraftChange: setDraft, onSend: () => send(draft) }
          : {
              kind: "thread",
              thread: (
                <>
                  <TranscriptColumn>
                    {messages.map(message => (
                      <UserTurn key={message.id}>{message.text}</UserTurn>
                    ))}
                  </TranscriptColumn>
                  <DraftComposer placeholder="Ask a side question…" onSend={send} />
                </>
              ),
            }
      }
    />
  );
}

function ProjectFiles({ active, changes }: { active: Example; changes: boolean }) {
  const [selected, setSelected] = useState<string | null>(null);
  const files =
    active.project === "protohq-platform"
      ? ["src/design/rules.ts", "src/design/rules.test.ts"]
      : ["internal/session/delivery.go", "internal/session/delivery_test.go"];
  const paths = changes ? files : [...files, "README.md", "LICENSE", "package.json"];
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <p className="border-b border-line px-4 py-3 text-small-body wrap-anywhere text-muted-foreground">
        {changes ? (active.branch ?? "Uncommitted changes") : active.project}
      </p>
      <FileTree
        className="min-h-0 flex-1"
        aria-label={changes ? "Changed files" : "Project files"}
        initialExpansion="open"
        paths={paths}
        selectedPath={selected}
        onSelect={setSelected}
        resetKey={active.id}
      />
      {selected && (
        <p className="border-t border-line p-3 font-mono text-meta wrap-anywhere">{selected}</p>
      )}
    </div>
  );
}

function PanelBody({ options }: { options: HeaderProps }) {
  const { panel, active } = options;
  if (panel === "Side chats") return <SideChats options={options} />;
  if (panel === "Move session")
    return (
      <div className="flex flex-col items-start gap-4 p-4 text-small-body">
        <p>Move this session from this computer to mac-studio?</p>
        <p className="text-muted-foreground">
          The destination uses its own checkout of {active.project}. This copy will be read-only.
        </p>
        {!options.viewer && (
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              onClick={() => {
                options.update({ move: "moved", state: "done", column: "done" });
                options.reveal(null);
              }}
            >
              Move session
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                options.update({ move: "after-turn", state: "running", column: "in_progress" });
                options.reveal(null);
              }}
            >
              After this turn
            </Button>
            <Button size="sm" variant="quiet" onClick={() => options.reveal(null)}>
              Cancel
            </Button>
          </div>
        )}
      </div>
    );
  if (panel === "Context")
    return (
      <div className="flex flex-col items-start gap-3 p-4 text-small-body">
        <Eyebrow>Earlier conversation</Eyebrow>
        <p>{active.answer}</p>
        <Button variant="outline" size="sm" onClick={() => options.select("design")}>
          Open current session
        </Button>
      </div>
    );
  if (panel === "Heartbeat" || panel === "Agent") return <AgentPanel options={options} />;
  if (panel === "Changes" || panel === "Files")
    return <ProjectFiles active={active} changes={panel === "Changes"} />;
  if (panel === "Terminal")
    return (
      <div className="flex-1 bg-sunken p-4 font-mono text-meta wrap-anywhere">
        <p className="text-muted-foreground">
          {active.computerName} · {active.project}
        </p>
        <p className="mt-4">$ git branch --show-current</p>
        <p>{active.branch ?? "main"}</p>
      </div>
    );
  const extension = active.panels?.find(item => item.name === panel);
  if (extension) {
    const items = extensionPanels[extension.name].rows;
    return (
      <div className="divide-y divide-line px-4">
        {items.map((title, index) => (
          <div key={title} className="flex items-center gap-2 py-3 text-small-body">
            <StateGlyph size="sm" state={index === 0 ? "done" : "running"} />
            {title}
          </div>
        ))}
      </div>
    );
  }
  return <SessionDetails options={options} />;
}

export function SessionPanel({ options }: { options: HeaderProps }) {
  return (
    <>
      {options.panel !== "Details" && (
        <div className="border-b border-line p-2">
          <Button variant="quiet" size="sm" onClick={() => options.reveal("Details")}>
            <ArrowLeft />
            Session details
          </Button>
        </div>
      )}
      <PanelBody options={options} />
    </>
  );
}

function Recovery({ options }: { options: HeaderProps }) {
  const { active, viewer, update } = options;
  return (
    <>
      {worktreeBlocked(active) && (
        <section className="flex flex-col items-start gap-3 p-4">
          <p>
            {active.worktree === "missing" ? "The worktree directory is missing." : active.answer}{" "}
            This session can use the project checkout instead.
          </p>
          {!viewer && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                update({
                  worktree: undefined,
                  pullRequestState: undefined,
                  branch: undefined,
                  state: "idle",
                  column: "in_review",
                });
                options.reveal(null);
              }}
            >
              Use project checkout
            </Button>
          )}
        </section>
      )}
      {active.stream && !active.computerOffline && (
        <section className="flex flex-col items-start gap-3 p-4">
          <p>
            {active.stream === "catching-up" || active.stream === "connecting"
              ? "Waiting for the latest messages."
              : "Live updates have stopped. The last saved messages are still available."}
          </p>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              update({ stream: undefined });
              options.reveal(null);
            }}
          >
            Reconnect
          </Button>
        </section>
      )}
    </>
  );
}
function AgentPanel({ options }: { options: HeaderProps }) {
  const { active, panel } = options;
  return (
    <div className="flex flex-col gap-3 p-4 text-small-body">
      <Eyebrow>{active.agent}</Eyebrow>
      {panel === "Agent" ? (
        <>
          <p>Review duplicate issues in {active.project}.</p>
          <p>Always-on · {active.agentMode === "paused" ? "Paused" : "Active"}</p>
        </>
      ) : (
        <>
          <p>Every 30 minutes · {active.agentMode === "paused" ? "Paused" : "Active"}</p>
          <p>Last check · {active.updatedLabel} ago</p>
          <p>{active.answer}</p>
        </>
      )}
    </div>
  );
}
