/**
 * Real CompozyOS session window chrome for transcript-components drafts.
 *
 * Key guarantees:
 * - Transcript column opens anchored at the bottom (`scrollAnchor="bottom"` default), matching
 *   the product transcript so tall cards, provenance chips, and replies stay above the composer.
 * - Sessions rail includes and selects `"Fix flaky checkout tests"` (`sess-checkout-flake`) with
 *   accurate group count, footer totals, synced PR checks, and aligned `"Claude Opus 5.5"` model.
 * - Header keeps `DraftStopAction` on active sessions (matching production `useSessionTopbarSlot`).
 */
import { MessageSquare } from "@compozy/ui/icons";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

import {
  SIDEBAR_COLLAPSE_BREAKPOINT_DEFAULT,
  SIDEBAR_PANEL_WIDTH_MD_BREAKPOINT,
  StateGlyph,
  cn,
  useSidebarViewport,
  type TopbarSlotValue,
} from "@compozy/ui";

import { ComputerChip } from "@/systems/computers/components/computer-chip";
import { COMPUTERS_PRO, type ComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import { SessionPullRequestChip } from "@/systems/session/components/session-pull-request-chip";
import type { SessionRuntimeLabel } from "@/systems/session/hooks/use-session-runtime-label";
import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { sessionRuntime } from "@/systems/session/mocks/runtime-fixture";
import type { SessionPayload } from "@/systems/session/types";

import {
  DraftStopAction,
  SessionsWindow,
  type SessionRailProps,
} from "../always-on-agents-shared/session-frame";
import {
  COMPOZY_ROW,
  GLOBAL_ROW,
  RELOADDEV_ROW,
} from "../always-on-agents-shared/sessions-fixtures";
import {
  AgentTurn,
  DraftComposer,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../always-on-agents-shared/transcript";
import { CHECKOUT_SESSION_PR_FACTS } from "./fixtures";

export { AgentTurn, DraftComposer, TranscriptColumn, UserTurn, WorkingLine };
export {
  FoldedToolTurn,
  TranscriptToolRow,
  UserTurnWithProvenance,
  type FoldedToolTurnProps,
  type TranscriptToolRowProps,
  type UserTurnWithProvenanceProps,
} from "./transcript-rows";

/** Linked computer fixture (`devbox` connected over SSH) for Screen 01 state 7. */
export const DEVBOX_COMPUTER: ComputerFixture = COMPUTERS_PRO[2]!;

const CHECKOUT_SESSION_ID = "sess-checkout-flake";

/** One consistent model label across the sidebar rail and the composer (F27). */
function draftRailRuntimeLabel(session: SessionPayload): SessionRuntimeLabel {
  const provider = session.runtime.effective.provider.trim() || "claude";
  if (provider === "codex") {
    return { provider: "codex", label: "Codex · GPT-6 Astra", model: "GPT-6 Astra" };
  }
  return { provider: "claude", label: "Claude · Claude Opus 5.5", model: "Claude Opus 5.5" };
}

function buildCheckoutSession(
  title: string,
  isRunning: boolean,
  prFacts: SessionPullRequestFacts | null
): SessionPayload {
  return {
    ...primarySessionFixture,
    id: CHECKOUT_SESSION_ID,
    name: title,
    agent_name: "claude",
    state: "active",
    badge: isRunning ? "running" : "done",
    board_column: isRunning ? "working" : "in_review",
    branch: prFacts?.branch ?? null,
    pull_request: prFacts?.pull_request ?? null,
    pull_request_lookup: prFacts?.pull_request_lookup ?? null,
    archived_at: null,
    updated_at: "2026-12-09T14:29:00Z",
    runtime: {
      ...sessionRuntime("claude"),
      effective: {
        provider: "claude",
        model: "claude-opus-5-5",
        reasoning_effort: "medium",
      },
    },
  };
}

function buildSessionRail(
  title: string,
  isRunning: boolean,
  prFacts: SessionPullRequestFacts | null
): SessionRailProps {
  return {
    extraSessions: {
      [CHECKOUT_SESSION_ID]: buildCheckoutSession(title, isRunning, prFacts),
    },
    runtimeLabel: draftRailRuntimeLabel,
    groups: [
      {
        name: "compozy",
        count: 4,
        rows: [CHECKOUT_SESSION_ID, "s4", "s2", "s9"],
        instances: COMPOZY_ROW,
        currentRow: CHECKOUT_SESSION_ID,
      },
      {
        name: "reloaddev",
        count: 1,
        rows: ["s1"],
        instances: RELOADDEV_ROW,
      },
    ],
    top: GLOBAL_ROW,
  };
}

/**
 * Scrollable transcript pane matching `TranscriptColumn` that opens anchored at the bottom (as the
 * real session transcript does) unless a state explicitly requests `anchor="top"`. Stops pinning
 * once the reader scrolls away from the bottom.
 */
function AnchoredTranscriptColumn({
  anchor = "bottom",
  className,
  children,
}: {
  anchor?: "bottom" | "top";
  className?: string;
  children: ReactNode;
}) {
  const scrollerRef = useRef<HTMLDivElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  const userScrolledUpRef = useRef(false);

  useLayoutEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller) return;
    userScrolledUpRef.current = false;

    const pin = () => {
      if (anchor === "top") {
        scroller.scrollTop = 0;
        return;
      }
      if (!userScrolledUpRef.current) {
        scroller.scrollTop = scroller.scrollHeight;
      }
    };

    pin();
    const content = contentRef.current;
    const observer =
      anchor === "bottom" && content && typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(pin)
        : null;
    if (content && observer) observer.observe(content);

    const onScroll = () => {
      if (anchor !== "bottom") return;
      const distanceFromBottom = scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop;
      userScrolledUpRef.current = distanceFromBottom > 24;
    };
    scroller.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      observer?.disconnect();
      scroller.removeEventListener("scroll", onScroll);
    };
  }, [anchor, children]);

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto" ref={scrollerRef}>
      <div
        className={cn("mx-auto flex w-full max-w-3xl flex-col gap-5 px-6 py-6", className)}
        ref={contentRef}
      >
        {children}
      </div>
    </div>
  );
}

export interface TranscriptSessionFrameProps {
  title?: string;
  project?: string;
  isRunning?: boolean;
  /** PR checks & branch facts shared by the topbar PR chip and the rail row (pass `null` for non-PR sessions). */
  prFacts?: SessionPullRequestFacts | null;
  /** Optional title for the inactive second tab in the OS window tabstrip. */
  secondTabTitle?: string;
  /** When set, mounts the real `ComputerChip` in the session header (state 7 `remote-computer`). */
  remoteComputer?: ComputerFixture | null;
  /** Transcript initial scroll anchor: `"bottom"` (product default) or `"top"`. */
  scrollAnchor?: "bottom" | "top";
  /** Optional composer above slot (docks / queued input rows). */
  composerAbove?: ReactNode;
  /** Optional overlay (e.g. ConfirmDialog in Screen 04). */
  overlay?: ReactNode;
  /** Gallery-only review annotation rendered strictly outside the product chrome. */
  galleryNote?: string;
  children: ReactNode;
}

/**
 * Full CompozyOS Sessions window framing every transcript-components screen.
 * Keeps the sessions rail open on desktop and automatically collapses it below 880 px
 * (including 390 px mobile captures) so cards never squeeze.
 */
export function TranscriptSessionFrame({
  title = "Fix flaky checkout tests",
  project = "compozy",
  isRunning = false,
  prFacts = CHECKOUT_SESSION_PR_FACTS,
  secondTabTitle = "Topbar PR chip — web slice",
  remoteComputer = null,
  scrollAnchor = "bottom",
  composerAbove,
  overlay,
  galleryNote,
  children,
}: TranscriptSessionFrameProps) {
  const viewport = useSidebarViewport({
    drawer: SIDEBAR_COLLAPSE_BREAKPOINT_DEFAULT,
    md: SIDEBAR_PANEL_WIDTH_MD_BREAKPOINT,
  });
  const isNarrow = viewport === "drawer";
  const [sentReplies, setSentReplies] = useState<readonly string[]>([]);

  const handleSend = (text: string) => {
    const trimmed = text.trim();
    if (!trimmed) return;
    setSentReplies(prev => [...prev, trimmed]);
  };

  const working = isRunning || sentReplies.length > 0;
  const rail = buildSessionRail(title, working, prFacts);

  // Production `useSessionTopbarSlot` renders `SessionPrimaryAction` (Stop session) on every
  // active session (`session.state === "active" || "starting"`), so keep it consistent across states.
  const topbar: TopbarSlotValue = {
    glyph: <StateGlyph size="sm" state={working ? "running" : "done"} />,
    glyphPresentation: "state",
    crumb: title,
    context: remoteComputer ? (
      <ComputerChip computer={remoteComputer} onOpenDetails={() => undefined} />
    ) : undefined,
    status: prFacts ? <SessionPullRequestChip controllable facts={prFacts} /> : undefined,
    actions: <DraftStopAction />,
  };

  const placeholder = remoteComputer
    ? `Message Claude on ${remoteComputer.name}`
    : "Message Claude";

  const windowNode = (
    <SessionsWindow
      activeTabId="checkout"
      className={galleryNote ? "h-full min-h-0 flex-1" : undefined}
      glyph={<MessageSquare />}
      key={isNarrow ? "narrow" : "wide"}
      overlay={overlay}
      project={project}
      rail={rail}
      railClosed={isNarrow}
      sessionBadge={1}
      tabs={[
        {
          id: "checkout",
          title,
          glyph: <StateGlyph size="sm" state={working ? "running" : "done"} />,
        },
        { id: "pr", title: secondTabTitle },
      ]}
      title={title}
      topbar={topbar}
    >
      <AnchoredTranscriptColumn
        anchor={scrollAnchor}
        className="@container/transcript px-3.5 py-5 sm:px-6 sm:py-6"
      >
        {children}
        {sentReplies.map((reply, index) => (
          <div className="flex flex-col gap-4" key={`reply-${index}`}>
            <UserTurn>{reply}</UserTurn>
            {index === sentReplies.length - 1 ? <WorkingLine who="Claude" /> : null}
          </div>
        ))}
      </AnchoredTranscriptColumn>
      <DraftComposer
        above={composerAbove}
        onSend={handleSend}
        placeholder={placeholder}
        runtime={{ provider: "claude", model: "claude-opus-5-5" }}
      />
    </SessionsWindow>
  );

  if (!galleryNote) return windowNode;

  return (
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-rail">
      <div className="min-h-0 flex-1 overflow-hidden">{windowNode}</div>
      <aside
        aria-label="Gallery review note"
        className="flex shrink-0 items-center gap-2 border-t border-line bg-rail px-4 py-1.5 text-transcript-caption text-subtle"
        data-slot="gallery-annotation"
      >
        <span className="shrink-0 rounded-xxs bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-muted-foreground">
          Gallery note
        </span>
        <span className="min-w-0 truncate">{galleryNote}</span>
      </aside>
    </div>
  );
}
