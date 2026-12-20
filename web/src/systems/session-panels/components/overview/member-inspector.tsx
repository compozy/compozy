import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, Eyebrow, Panel, Skeleton } from "@compozy/ui";
import { ArrowLeft } from "@compozy/ui/icons";
import { useId, useLayoutEffect, useRef } from "react";

import type { PanelScope } from "@/systems/session-panels/adapters/session-panels-api";
import { RowActions } from "@/systems/session-panels/components/blocks/list-row";
import { MemberActivity } from "@/systems/session-panels/components/overview/member-activity";
import { MemberDetail } from "@/systems/session-panels/components/overview/member-detail";
import { useInspectedMember } from "@/systems/session-panels/hooks/use-inspected-member";
import { usePanelBlockHost } from "@/systems/session-panels/hooks/use-panel-block-host";
import { panelSessionFacts } from "@/systems/session-panels/lib/panel-bound-session";
import { panelRowDetail } from "@/systems/session-panels/lib/panel-list-row";
import type { PanelMemberCell } from "@/systems/session-panels/lib/panel-member-roster";
import type { PanelBlock } from "@/systems/session-panels/types";

interface InspectorProps {
  cell?: PanelMemberCell;
  scope: PanelScope;
  swarmId: string | undefined;
  onBack: () => void;
  onViewMembers?: () => void;
  onOpenFull?: (id: string) => void;
}

function UnavailableMember({ deleted = false }: { deleted?: boolean }) {
  const locale = useLocale();

  return (
    <p role="status" className="m-0 text-small-body text-muted-foreground">
      {deleted
        ? m.panels_this_session_no_longer_exists({}, { locale })
        : m.panels_member_details_unavailable({}, { locale })}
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

// Rebuild only the evidence emitted by panelRoster.detail. A missing dialog title
// makes a form inline, and a section can contain controls of its own.
function retainedEvidence(blocks: readonly PanelBlock[] = []): PanelBlock[] {
  return blocks.flatMap<PanelBlock>(block => {
    if (block.type === "section") {
      const children = retainedEvidence(block.blocks);
      return children.length ? [{ type: "section", title: block.title, blocks: children }] : [];
    }
    if (block.type !== "text") return [];
    if (!block.spans?.length) return block.text ? [{ type: "text", text: block.text }] : [];
    const spans = block.spans.filter(
      span =>
        span.type === "text" ||
        span.type === "code" ||
        (span.type === "tab" && span.id === "messages" && /^[1-9]\d*$/.test(span.ref ?? ""))
    );
    return spans.length ? [{ type: "text", spans }] : [];
  });
}

function InspectedMember({
  cell,
  swarmId,
  scope,
  onOpenFull,
}: Omit<InspectorProps, "onBack" | "cell"> & { cell: PanelMemberCell }) {
  const locale = useLocale();

  const { renderBlocks } = usePanelBlockHost();
  const { row } = cell;
  const bound = useInspectedMember(row.session_id ?? "", scope);
  if (bound.kind === "loading") return <Skeleton className="h-16 w-full rounded-lg" />;
  if (bound.kind === "unavailable") return <UnavailableMember />;
  if (bound.kind === "deleted" || !hasCurrentComposer(row, swarmId)) {
    const evidence = retainedEvidence(row.detail);
    return (
      <>
        {bound.kind === "deleted" ? <UnavailableMember deleted /> : null}
        <MemberDetail
          title={row.title}
          subtitle={row.subtitle}
          updates={evidence.length ? renderBlocks(evidence) : null}
        />
      </>
    );
  }

  const { session } = bound;
  const { details, dialogs } = panelRowDetail(row.detail, false);
  return (
    <MemberDetail
      title={row.title}
      subtitle={row.subtitle}
      evidence={details}
      updates={details.length ? renderBlocks(details) : null}
      current={{
        facts: panelSessionFacts(session, locale),
        onOpenFull: onOpenFull ? () => onOpenFull(session.id) : undefined,
        actions: <RowActions actions={row.actions ?? []} dialogs={dialogs} title={row.title} />,
        activity: <MemberActivity session={session} />,
      }}
    />
  );
}

export function MemberInspector({
  cell,
  swarmId,
  scope,
  onBack,
  onViewMembers,
  onOpenFull,
}: InspectorProps) {
  const locale = useLocale();

  const sizeLimitId = useId();
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    back.current?.focus({ preventScroll: true });
  }, []);
  return (
    <Panel
      aria-label={m.panels_member_inspector({}, { locale })}
      className="absolute inset-0 z-10 rounded-none border-0 bg-canvas shadow-none"
      bodyClassName="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto overscroll-contain p-4"
      meta={
        <Button ref={back} type="button" size="xs" variant="quiet" onClick={onBack}>
          <ArrowLeft aria-hidden="true" /> {m.panels_back({}, { locale })}
        </Button>
      }
      right={<Eyebrow>{m.panels_member_inspector({}, { locale })}</Eyebrow>}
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
        <InspectedMember cell={cell} swarmId={swarmId} scope={scope} onOpenFull={onOpenFull} />
      ) : onViewMembers ? (
        <>
          <p id={sizeLimitId} role="status" className="m-0 text-small-body text-muted-foreground">
            {m.panels_the_panel_reached_its_size_limit_open_members({}, { locale })}
          </p>
          <Button
            aria-describedby={sizeLimitId}
            className="self-start"
            onClick={onViewMembers}
            size="sm"
            type="button"
            variant="quiet"
          >
            {m.panels_view_members({}, { locale })}
          </Button>
        </>
      ) : (
        <UnavailableMember />
      )}
    </Panel>
  );
}
