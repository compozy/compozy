/**
 * Clean, network-guard-safe CompozyOS Sessions window shell for the
 * `session-checkpoint-rewind` prototype. Composes real shell primitives
 * (`DraftShell`, `SessionListToolbar`, `RemoteSessionRow`, `SessionListTotals`,
 * `SessionPrimaryAction`, `SessionPanelToggle`, `SessionViewToggle`,
 * `WorkspaceBadge`, `RuntimeSelector`, `InputGroup`) without pulling any
 * container-bound runtime hooks (`SessionVoiceButton`, `SessionListGroupToggle`).
 */
import {
  ArrowUp,
  FileDiff,
  FolderOpen,
  MessageSquare,
  Paperclip,
  Square,
  SquareTerminal,
  TriangleAlert,
} from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  cn,
  InputGroup,
  InputGroupButton,
  SearchInput,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type TopbarSlotValue,
} from "@compozy/ui";

import { ThreadContentRail } from "@/components/assistant-ui/session-thread-content-rail";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import {
  RuntimeSelector,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";
import { SessionViewToggle } from "@/systems/session/components/session-board/session-view-toggle";
import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";
import { SessionListTotals } from "@/systems/session/components/session-list/session-list-totals";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";
import { SESSION_SIDEBAR_DEFAULT_WIDTH } from "@/systems/session/lib/session-sidebar-width";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { RUNTIME_MODELS, RUNTIME_PROVIDERS } from "../always-on-agents-shared/sessions-fixtures";
import { RemoteSessionRow } from "../remote-computers-shared-sessions/remote-sessions-sidebar-parts";

function SidebarRail({
  drawer,
  open,
  onClose,
  children,
}: {
  drawer: boolean;
  open: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  if (!drawer) return open ? children : null;
  return (
    <Sheet
      disablePointerDismissal={false}
      modal
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open={open}
    >
      <SheetContent
        className="w-auto max-w-[min(20rem,88vw)] gap-0 rounded-none border-r border-line bg-sidebar p-0"
        showCloseButton={false}
        side="left"
      >
        <SheetTitle className="sr-only">Sessions</SheetTitle>
        <SheetDescription className="sr-only">
          Browse and filter workspace sessions.
        </SheetDescription>
        {children}
      </SheetContent>
    </Sheet>
  );
}

const DRAWER_MEDIA_QUERY = "(max-width: 879.98px)";

const TOPBAR_STATES = {
  running: "running",
  attention: "attention",
  done: "done",
  idle: "idle",
} as const;

function WindowToolButton({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={<Button aria-label={label} size="icon-sm" type="button" variant="quiet" />}
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function RewindSidebar({
  sessions,
  activeSessionId,
}: {
  sessions: readonly RemoteSessionRowEntry[];
  activeSessionId: string;
}) {
  const [query, setQuery] = useState("");
  const normalized = query.trim().toLowerCase();
  const filtered =
    normalized.length === 0
      ? sessions
      : sessions.filter(
          item =>
            item.title.toLowerCase().includes(normalized) ||
            item.project.toLowerCase().includes(normalized)
        );

  const grouped = new Map<string, RemoteSessionRowEntry[]>();
  for (const entry of filtered) {
    const bucket = grouped.get(entry.project) ?? [];
    bucket.push(entry);
    grouped.set(entry.project, bucket);
  }

  return (
    <aside
      aria-label="Sessions"
      className="flex h-full shrink-0 flex-col bg-sidebar text-fg"
      style={{ width: SESSION_SIDEBAR_DEFAULT_WIDTH }}
    >
      <div className="px-2.5 pt-2.5 pb-1.5">
        <SearchInput
          aria-label="Search sessions"
          onChange={value => setQuery(value)}
          placeholder="Search sessions…"
          value={query}
        />
      </div>

      <SessionListToolbar
        foldAll={null}
        groupBy="project"
        groupByOptions={["none", "project"]}
        onFoldAllChange={() => undefined}
        onGroupByChange={() => undefined}
        onNewSession={() => undefined}
        onShelfChange={() => undefined}
        onShowEmptyProjectsChange={() => undefined}
        onSortChange={() => undefined}
        shelf="active"
        showEmptyProjects={false}
        sort="last_activity"
        testIdPrefix="rewind-proto-sidebar"
      />

      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-2 py-2">
        {[...grouped.entries()].map(([project, rows]) => (
          <div className="flex flex-col gap-0.5" key={project}>
            <div className="flex items-center gap-1.5 px-2 py-1 text-eyebrow font-medium text-subtle">
              <WorkspaceBadge identity={{ kind: "project", name: project }} variant="meta" />
              <span className="ms-auto tabular-nums text-faint">{rows.length}</span>
            </div>
            {rows.map(entry => (
              <RemoteSessionRow
                current={entry.id === activeSessionId}
                entry={entry}
                hideProject
                key={entry.id}
                onSelect={() => undefined}
              />
            ))}
          </div>
        ))}
      </div>

      <SessionListTotals
        testIdPrefix="rewind-sidebar"
        totals={{
          idle: sessions.filter(s => s.state === "idle" || s.state === "done").length,
          needsYou: sessions.filter(s => s.state === "attention").length,
          working: sessions.filter(s => s.state === "running").length,
        }}
      />
    </aside>
  );
}

export interface RewindComposerConfig {
  above?: ReactNode;
  placeholder?: string;
  disabled?: boolean;
  isRunning?: boolean;
  draftText?: string;
  onDraftChange?: (value: string) => void;
  onSubmit?: () => void;
  replace?: ReactNode;
}

export function RewindDefaultComposer({
  above,
  placeholder = "Send a message — type / for commands, @ to mention",
  disabled = false,
  isRunning = false,
  draftText,
  onDraftChange,
  onSubmit,
}: RewindComposerConfig) {
  const [localDraft, setLocalDraft] = useState("");
  const [runtime, setRuntime] = useState<RuntimeSelectorValue>({
    provider: "claude",
    model: "claude-opus-5-5",
    reasoning_effort: "",
  });
  const value = draftText ?? localDraft;
  const setValue = onDraftChange ?? setLocalDraft;

  return (
    <div className="bg-canvas" data-testid="composer-shell">
      <ThreadContentRail className="mx-auto w-full max-w-3xl pt-2 pb-5" inset="px-4">
        <div className="group/composer relative flex min-w-0 flex-col gap-2 px-2">
          {above}
          <InputGroup variant="composer">
            <div
              className="flex min-w-0 flex-col gap-transcript-inline-gap"
              data-testid="session-composer-stack"
            >
              <textarea
                aria-label="Session prompt"
                className={cn(
                  "max-h-40 min-h-6 w-full resize-none bg-transparent text-body leading-relaxed text-fg outline-none placeholder:text-subtle",
                  disabled && "opacity-60"
                )}
                data-testid="composer-input"
                disabled={disabled}
                onChange={event => setValue(event.target.value)}
                onKeyDown={event => {
                  if (event.key === "Enter" && !event.shiftKey) {
                    event.preventDefault();
                    onSubmit?.();
                  }
                }}
                placeholder={placeholder}
                rows={1}
                value={value}
              />

              <div className="flex min-h-(--size-button-icon-default) min-w-0 items-end justify-end gap-2">
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                  <RuntimeSelector
                    disabled={disabled}
                    models={RUNTIME_MODELS as unknown as RuntimeModelOption[]}
                    onChange={setRuntime}
                    providers={RUNTIME_PROVIDERS as RuntimeProviderOption[]}
                    value={runtime}
                    variant="composer"
                  />
                  {!disabled ? (
                    <InputGroupButton
                      aria-label="Attach files"
                      size="tool-icon"
                      type="button"
                      variant="quiet"
                    >
                      <Paperclip aria-hidden="true" className="size-3.5" />
                    </InputGroupButton>
                  ) : null}
                </div>

                {isRunning ? (
                  <InputGroupButton
                    aria-label="Stop generation"
                    className="text-muted-foreground hover:bg-destructive-tint hover:text-destructive"
                    size="send"
                    type="button"
                    variant="secondary"
                  >
                    <Square aria-hidden="true" className="size-3 fill-current" />
                  </InputGroupButton>
                ) : (
                  <InputGroupButton
                    aria-label="Send message"
                    disabled={disabled || value.trim().length === 0}
                    onClick={onSubmit}
                    size="send"
                    type="button"
                    variant="default"
                  >
                    <ArrowUp aria-hidden="true" className="size-3.5" />
                  </InputGroupButton>
                )}
              </div>
            </div>
          </InputGroup>
        </div>
      </ThreadContentRail>
    </div>
  );
}

export interface RewindSessionWindowProps {
  activeSession: RemoteSessionRowEntry;
  sessions: readonly RemoteSessionRowEntry[];
  scope: string;
  transcript: ReactNode;
  composer?: RewindComposerConfig;
  overlay?: ReactNode;
}

export function RewindSessionWindow({
  activeSession,
  sessions,
  scope,
  transcript,
  composer,
  overlay,
}: RewindSessionWindowProps) {
  const isDrawer = useMediaQuery(DRAWER_MEDIA_QUERY);
  const [desktopRailOpen, setDesktopRailOpen] = useState(true);
  const [drawerOpen, setDrawerOpen] = useState(false);

  const railOpen = isDrawer ? drawerOpen : desktopRailOpen;
  const toggleRail = () => {
    if (isDrawer) setDrawerOpen(open => !open);
    else setDesktopRailOpen(open => !open);
  };

  const needsYouCount = sessions.filter(entry => entry.state === "attention").length;

  const topbarGlyph =
    activeSession.state === "attention" ? (
      <TriangleAlert aria-hidden="true" className="size-3.5 text-attn" />
    ) : (
      <StateGlyph size="sm" state={TOPBAR_STATES[activeSession.state]} />
    );

  const topbar: TopbarSlotValue = {
    glyph: topbarGlyph,
    glyphPresentation: "state",
    crumb: activeSession.title,
    actions: (
      <>
        {!isDrawer ? (
          <>
            <WindowToolButton label="Terminal">
              <SquareTerminal aria-hidden="true" className="size-4" />
            </WindowToolButton>
            <WindowToolButton label="Files">
              <FolderOpen aria-hidden="true" className="size-4" />
            </WindowToolButton>
            <WindowToolButton label="Review">
              <FileDiff aria-hidden="true" className="size-4" />
            </WindowToolButton>
          </>
        ) : null}
        {activeSession.state === "running" || activeSession.state === "attention" ? (
          <SessionPrimaryAction
            controlsBusy={false}
            isStopping={false}
            isUnarchiving={false}
            onStop={() => undefined}
            onUnarchive={() => undefined}
            showStopAction
            showUnarchiveAction={false}
          />
        ) : null}
        <SessionPanelToggle onToggle={toggleRail} open={railOpen} panel="sidebar" />
        {!isDrawer ? (
          <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />
        ) : null}
      </>
    ),
    overflow: isDrawer ? undefined : (
      <SessionViewToggle onValueChange={() => undefined} value="list" />
    ),
  };

  return (
    <DraftShell
      app="sessions"
      glyph={<MessageSquare />}
      leading={
        isDrawer ? undefined : (
          <WorkspaceBadge
            identity={{ kind: "project", name: activeSession.project }}
            variant="chrome"
          />
        )
      }
      notifications={needsYouCount}
      overlay={overlay}
      scope={scope}
      sessionBadge={needsYouCount}
      title={activeSession.title}
      topbar={topbar}
    >
      <div className="relative flex min-h-0 min-w-0 flex-1">
        <SidebarRail drawer={isDrawer} onClose={() => setDrawerOpen(false)} open={railOpen}>
          <RewindSidebar activeSessionId={activeSession.id} sessions={sessions} />
        </SidebarRail>

        <div
          className={cn(
            "flex min-w-0 flex-1 flex-col bg-canvas",
            !isDrawer && railOpen && "border-l border-line"
          )}
        >
          {transcript}
          {composer?.replace ?? <RewindDefaultComposer {...composer} />}
        </div>
      </div>
    </DraftShell>
  );
}
