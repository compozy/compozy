import { Button, Pill, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ArrowRightLeft, FolderGit2, FolderXIcon, GitFork, Hourglass } from "@compozy/ui/icons";
import { SessionStatusLine } from "@/systems/session/components/session-status-line";
import { SessionTransportChip } from "@/systems/session/components/session-transport-chip";
import { SessionUnrestrictedBadge } from "@/systems/session/components/session-unrestricted-badge";
import { SessionTransportContext } from "@/systems/session/lib/session-transcript-thread-context-value";
import { SESSION_TRANSPORT_LIVE } from "@/systems/session/lib/session-transport";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import type { WorktreeChipState } from "@/systems/workspace/components/worktree-state-chip";
import { studio, type Example } from "./sessions.fixtures";
import type { HeaderProps } from "./header";

export function hasSessionSignals(active: Example) {
  return Boolean(
    active.move ||
    active.archived ||
    active.unrestricted ||
    active.worktree ||
    (active.stream && !active.computerOffline) ||
    active.agentMode ||
    active.superseded
  );
}

export function OriginLink({ options }: { options: HeaderProps }) {
  const { origin, select } = options;
  if (!origin) return null;
  const Glyph = origin.kind === "fork" ? GitFork : ArrowRightLeft;
  const label = origin.replacement ? "Switched" : origin.kind === "fork" ? "Forked" : "Continued";
  const full = origin.verb + " " + origin.pillSubject;
  const content = (
    <>
      <Glyph aria-hidden className="size-3.5" />
      {label}
    </>
  );
  const style =
    "inline-flex h-6.5 items-center gap-1.5 rounded-md px-2 text-eyebrow font-medium text-muted-foreground";
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          origin.linkable ? (
            <Button
              data-testid="session-origin-pill"
              data-link="true"
              aria-label={full + ". Open source session"}
              size="sm"
              variant="quiet"
              className={style}
              onClick={() => select(origin.parentSessionId)}
            />
          ) : (
            <span
              data-testid="session-origin-pill"
              data-link="false"
              aria-label={full}
              className={style}
              tabIndex={0}
            />
          )
        }
      >
        {content}
      </TooltipTrigger>
      <TooltipContent side="bottom" className="max-w-80 text-wrap wrap-anywhere">
        {full}
        {origin.linkable ? "" : " · Source unavailable"}
      </TooltipContent>
    </Tooltip>
  );
}

function Transport({ options }: { options: HeaderProps }) {
  const { active, update } = options;
  const stream = active.stream;
  if (!stream || active.computerOffline) return null;
  const phase =
    stream === "reconnecting"
      ? "waiting-reconnect"
      : stream === "disconnected"
        ? "failed"
        : stream === "connecting"
          ? "connecting"
          : "live";
  return (
    <SessionTransportContext
      value={{
        ...SESSION_TRANSPORT_LIVE,
        phase,
        reconnectAttempt: stream === "reconnecting" ? 3 : stream === "disconnected" ? 6 : 0,
        catchingUp: stream === "catching-up",
        degradedAt: 1,
        retry: () => update({ stream: undefined }),
      }}
    >
      <SessionTransportChip windowLive={stream !== "paused"} />
    </SessionTransportContext>
  );
}

const WORKTREE_SIGNAL = {
  pending: { icon: Hourglass, tone: "text-warning" },
  missing: { icon: FolderXIcon, tone: "text-warning" },
  error: { icon: FolderXIcon, tone: "text-destructive" },
  failed: { icon: FolderXIcon, tone: "text-destructive" },
  discovered: { icon: FolderGit2, tone: "text-muted-foreground" },
} satisfies Record<WorktreeChipState, { icon: typeof FolderGit2; tone: string }>;

export function SessionSignals({ options }: { options: HeaderProps }) {
  const { active, select, viewer, update, reveal } = options;
  const { move, archived, worktree } = active;
  const signal = worktree && WORKTREE_SIGNAL[worktree];
  return (
    <>
      {active.unrestricted && <SessionUnrestrictedBadge />}
      {signal && (
        <Button
          variant="quiet"
          size="sm"
          className={"h-6.5 gap-1.5 rounded-md px-2 text-eyebrow " + signal.tone}
          onClick={() => reveal("Details")}
        >
          <signal.icon aria-hidden className="size-3.5" />
          Worktree {worktree}
        </Button>
      )}
      {active.agentMode && (
        <Pill size="xs">{active.agentMode === "paused" ? "Paused" : "Always-on"}</Pill>
      )}
      {active.superseded && (
        <Button variant="quiet" size="xs" onClick={() => select("design")}>
          Switched to Spec conductor
        </Button>
      )}
      {active.stream && <Transport options={options} />}
      {(move || archived) && (
        <SessionStatusLine
          session={{
            ...primarySessionFixture,
            badge: active.state === "attention" ? "needs-attention" : active.state,
            archived_at: archived ? "2026-12-18T02:08:00Z" : null,
          }}
          showState={false}
          move={
            move && move !== "moved"
              ? {
                  phase: move,
                  targetName: studio.name,
                  onAction: viewer
                    ? undefined
                    : move === "review"
                      ? () => reveal("Move session")
                      : () => update({ move: undefined }),
                }
              : null
          }
          movedTo={move === "moved" ? studio.name : null}
        />
      )}
    </>
  );
}
