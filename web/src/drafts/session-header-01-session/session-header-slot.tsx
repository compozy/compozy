import { StateGlyph, type TopbarSlotValue } from "@compozy/ui";
import { ComputerChip } from "@/systems/computers/components/computer-chip";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";
import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";
import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { TRIAGE } from "../always-on-agents-shared/fixtures";
import { SessionActions, ListControls, type HeaderProps } from "./header";
import { ExtensionPanels } from "./panels";
import { WorkLink } from "./work-menu";
import { SessionSignals, OriginLink } from "./signals";
import { showInlineWork, hasSessionSignals } from "./header-state";
export function sessionHeader(options: HeaderProps): TopbarSlotValue {
  const { active, phone, compact, stopped, viewer, computer, reconnect, origin, update } = options;
  const start = <ListControls options={options} />;
  if (options.mode === "kanban") return { start, crumb: "Sessions" };
  const roomy = !compact && (!options.rail || options.wide);
  const showComputer =
    !active.isLocal &&
    !phone &&
    ((active.computerOffline && (!origin || roomy)) ||
      (roomy && !origin && !active.stream && !active.unrestricted && !active.worktree));
  const glyph = stopped ? "stopped" : active.computerOffline ? "idle" : active.state;
  const canControl = !viewer && !active.computerOffline && active.move !== "moved";
  const canStop =
    canControl &&
    !stopped &&
    !active.agentMode &&
    !active.archived &&
    !active.superseded &&
    (!active.move || active.move === "after-turn") &&
    active.state !== "done";
  const showWork = showInlineWork(options);
  const signals = hasSessionSignals(active);
  return {
    start,
    leading:
      roomy && !active.agentMode ? (
        <WorkspaceBadge
          identity={
            active.userScope
              ? { kind: "user", name: "User" }
              : { kind: "project", name: active.project }
          }
          variant="chrome"
        />
      ) : undefined,
    glyph: active.agentMode ? (
      <AgentAvatar
        appearance={TRIAGE.appearance}
        label={active.agent}
        size={20}
        state={active.seenRequired ? "needs-you" : "idle"}
        quietIdle
      />
    ) : (
      <StateGlyph size="sm" state={glyph} label={active.computerOffline ? "Offline" : glyph} />
    ),
    glyphPresentation: "state",
    context:
      origin && !phone && (!active.stream || options.wide) ? (
        <OriginLink options={options} />
      ) : undefined,
    actions: (
      <>
        {showWork && <WorkLink options={options} />}
        {!phone && signals && <SessionSignals options={options} />}
        {showComputer && (
          <ComputerChip
            computer={computer}
            className="border-transparent bg-transparent hover:border-transparent"
            onReconnect={reconnect}
          />
        )}
        {!phone && (showComputer || showWork || signals) && (
          <span aria-hidden className="mx-1 h-4 w-px bg-line" />
        )}
        {canControl && active.archived && (
          <SessionPrimaryAction
            showStopAction={false}
            showUnarchiveAction
            isStopping={false}
            isUnarchiving={false}
            controlsBusy={Boolean(active.stream)}
            onStop={options.stop}
            onUnarchive={() => update({ archived: false, state: "idle", column: "in_review" })}
          />
        )}
        <ExtensionPanels key={"panels-" + active.id} options={options} />
        <SessionActions key={active.id} options={options} canStop={canStop} />
      </>
    ),
  };
}
