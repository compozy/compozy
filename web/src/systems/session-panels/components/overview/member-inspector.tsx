import { Button, Eyebrow, Panel, Skeleton } from "@compozy/ui";
import { ArrowLeft, ArrowUpRight } from "@compozy/ui/icons";
import { useLayoutEffect, useRef } from "react";

import type { PanelScope } from "../../adapters/session-panels-api";
import { useInspectedMember } from "../../hooks/use-inspected-member";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { panelSessionFacts, type PanelSessionFacts } from "../../lib/panel-bound-session";
import { panelRowDetail } from "../../lib/panel-list-row";
import type { PanelMemberCell } from "../../lib/panel-member-roster";
import { MemberActivity } from "./member-activity";
import { RowActions } from "../blocks/list-row";
import { PanelMemberAvatar } from "../blocks/panel-member-avatar";
import { MemberSessionState } from "../blocks/panel-session-row";

interface InspectorProps {
  cell?: PanelMemberCell;
  scope: PanelScope;
  swarmId: string | undefined;
  onBack: () => void;
  onOpenFull?: (id: string) => void;
}

function UnavailableMember({ deleted = false }: { deleted?: boolean }) {
  return (
    <p role="status" className="m-0 text-small-body text-muted-foreground">
      {deleted ? "This session no longer exists." : "Member details unavailable."}
    </p>
  );
}

// panel_members.go emits a targeted composer only for a current, live, unarchived
// member of an unfinished Swarm. A historical lead can now be running another Swarm.
function hasCurrentComposer(row: PanelMemberCell["row"], swarmId: string | undefined) {
  if (!swarmId) return false;
  return (
    row.detail?.some(block => {
      if (block.type !== "composer") return false;
      const action = block.submit?.action;
      return action?.tool === "ext__swarm__post" && action.input?.swarm_id === swarmId;
    }) ?? false
  );
}

function MemberRuntime({
  facts,
  sessionId,
  onOpenFull,
}: {
  facts: PanelSessionFacts;
  sessionId: string;
  onOpenFull: InspectorProps["onOpenFull"];
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-meta text-muted-foreground">
      {facts.runtime ? <span className="min-w-0 truncate">{facts.runtime}</span> : null}
      {facts.branch ? (
        <span className="min-w-0 truncate font-mono text-mono-id" title={facts.branch}>
          {facts.branch}
        </span>
      ) : null}
      {onOpenFull ? (
        <Button
          variant="quiet"
          size="xs"
          type="button"
          className="ms-auto"
          onClick={() => onOpenFull(sessionId)}
        >
          Open full session <ArrowUpRight aria-hidden="true" />
        </Button>
      ) : null}
    </div>
  );
}

function MemberDetail({
  cell,
  swarmId,
  scope,
  onOpenFull,
}: Omit<InspectorProps, "onBack" | "cell"> & { cell: PanelMemberCell }) {
  const { renderBlocks } = usePanelBlockHost();
  const { row } = cell;
  const bound = useInspectedMember(row.session_id ?? "", scope);
  if (bound.kind === "loading") return <Skeleton className="h-16 w-full rounded-lg" />;
  if (bound.kind !== "live") return <UnavailableMember deleted={bound.kind === "deleted"} />;
  const session = hasCurrentComposer(row, swarmId) ? bound.session : undefined;
  const facts = session && panelSessionFacts(session);
  const { details, dialogs } = panelRowDetail(row.detail, !session);
  return (
    <>
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <PanelMemberAvatar name={row.title} size={36} />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <h2 className="m-0 truncate text-body font-semibold text-fg-strong" title={row.title}>
              {row.title}
            </h2>
            {facts ? (
              <MemberSessionState facts={facts} />
            ) : (
              <span className="text-meta text-muted-foreground">Swarm history</span>
            )}
          </div>
          {session ? (
            <RowActions actions={row.actions ?? []} dialogs={dialogs} title={row.title} />
          ) : null}
        </div>
        {row.subtitle ? (
          <p className="m-0 text-small-body text-fg [overflow-wrap:anywhere]">{row.subtitle}</p>
        ) : null}
        {session && facts ? (
          <MemberRuntime facts={facts} sessionId={session.id} onOpenFull={onOpenFull} />
        ) : null}
      </div>
      {session ? <MemberActivity session={session} /> : null}
      {details.length ? (
        <div className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-4">
          <Eyebrow>Swarm updates</Eyebrow>
          {renderBlocks(details)}
        </div>
      ) : null}
    </>
  );
}

export function MemberInspector({ cell, swarmId, scope, onBack, onOpenFull }: InspectorProps) {
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    back.current?.focus({ preventScroll: true });
  }, []);
  return (
    <Panel
      aria-label="Member inspector"
      className="absolute inset-0 z-10 rounded-none border-0 bg-canvas shadow-none"
      bodyClassName="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto overscroll-contain p-4"
      title={
        <Button ref={back} type="button" size="xs" variant="quiet" onClick={onBack}>
          <ArrowLeft aria-hidden="true" /> Back
        </Button>
      }
      right={<Eyebrow>Member inspector</Eyebrow>}
      onKeyDown={event => {
        if (
          event.key !== "Escape" ||
          event.defaultPrevented ||
          !event.currentTarget.contains(event.target as Node)
        )
          return;
        event.preventDefault();
        event.stopPropagation();
        onBack();
      }}
    >
      {cell ? (
        <MemberDetail cell={cell} swarmId={swarmId} scope={scope} onOpenFull={onOpenFull} />
      ) : (
        <UnavailableMember />
      )}
    </Panel>
  );
}
