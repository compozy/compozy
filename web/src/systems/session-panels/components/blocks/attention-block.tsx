import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { AgentAvatar, cn, Dock, Eyebrow, Skeleton, StateGlyph, Time } from "@compozy/ui";
import { Lock, TriangleAlert } from "@compozy/ui/icons";
import { use, useState } from "react";

// Deep import: the session barrel reaches this system through the window, so a barrel edge here
// would close a cycle.
import { useSessionDetails } from "@/systems/session/hooks/use-sessions";

import { panelAttentionAsks, uniqueSessionIds } from "../../lib/panel-attention";
import { panelBoundSession } from "../../lib/panel-bound-session";
import { panelKeyedEntries } from "../../lib/panel-keys";
import type { PanelBlock, PanelItem } from "../../types";
import { WorkViewsContext } from "../overview/work-views";
import { AttentionSessionAsk } from "./attention-session-ask";
import { PanelActionButton } from "./panel-action-button";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PanelSpanRun } from "./text-block";

function ProgramItemOrigin({ item }: { item: PanelItem }) {
  const { extensionName, inspectMember, memberSessionId } = usePanelBlockHost();
  const target = item.author && memberSessionId?.(item.author);
  return (
    <span className="inline-flex items-center gap-1.5 text-micro text-subtle">
      {item.author ? (
        <AgentAvatar
          appearance={{ avatar: "generated", seed: item.author }}
          label={item.author}
          quietIdle
          size={18}
          state="idle"
        />
      ) : null}
      {target && inspectMember ? (
        <button
          type="button"
          className="truncate rounded-sm outline-none hover:underline focus-visible:shadow-focus-ring"
          onClick={event => inspectMember(target, event.currentTarget)}
        >
          {item.author}
        </button>
      ) : (
        <span className="truncate">{item.author || extensionName}</span>
      )}
      {item.since ? (
        <>
          <span aria-hidden="true">·</span>
          <Time className="shrink-0" iso={item.since} />
        </>
      ) : null}
    </span>
  );
}

function ProgramItemActions({ item, inline }: { item: PanelItem; inline: boolean }) {
  const actions = item.actions ?? [];
  if (actions.length === 0 && !item.spans?.length) return null;
  return (
    <Dock.Actions
      className={cn(
        "flex-wrap justify-end border-t border-line pt-2.5",
        inline && "@min-[32rem]/work-panel:border-t-0 @min-[32rem]/work-panel:pt-0"
      )}
    >
      {item.spans?.length ? <PanelSpanRun spans={item.spans} /> : null}
      {actions.map(action => (
        <PanelActionButton action={action} key={action.id} size="sm" />
      ))}
    </Dock.Actions>
  );
}

function isSessionShortcut(item: PanelItem) {
  return !item.actions?.length && item.spans?.length === 1 && item.spans[0]?.type === "session";
}

/** A program item (a stall, a reached limit): text and actions that run the program's tools. */
function AttentionProgramItem({ item, first }: { item: PanelItem; first: boolean }) {
  const workViews = use(WorkViewsContext);
  const inline = Boolean(workViews) && isSessionShortcut(item);
  const failed = workViews && (item.kind === "failed" || item.kind === "failed_add");
  return (
    <Dock
      className={cn(
        "gap-2.5 p-3",
        inline && "@min-[32rem]/work-panel:flex-row @min-[32rem]/work-panel:items-center"
      )}
      data-testid={`panel-attention-item-${item.id ?? ""}`}
    >
      <Dock.Head
        className={cn(
          "flex-nowrap items-start gap-2",
          inline && "min-w-0 @min-[32rem]/work-panel:flex-1"
        )}
      >
        <span className="mt-0.5 shrink-0">
          <StateGlyph size="md" state={failed ? "failed" : first ? "attention" : "queued"} still />
        </span>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Dock.Title className="text-small-body leading-snug" multiline>
            {item.text}
          </Dock.Title>
          <ProgramItemOrigin item={item} />
        </span>
      </Dock.Head>
      <ProgramItemActions item={item} inline={inline} />
    </Dock>
  );
}

function UnavailableSessions({ count }: { count: number }) {
  const locale = useLocale();

  return (
    <p
      className="m-0 flex items-center gap-2 rounded-md px-1 py-1 text-meta text-muted-foreground"
      data-testid="panel-attention-unavailable"
    >
      <Lock aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      {count === 1
        ? m.panels_1_session_is_unavailable({}, { locale })
        : m.panels_count_sessions_are_unavailable({ count }, { locale })}
    </p>
  );
}

/**
 * `attention` (ADR-007 decision 10, UT-051): the pending questions and approvals of the bound
 * sessions, oldest first, each with the session's native answer control; then the program
 * items. The swarm adds no attention system: an ask answered anywhere leaves this list.
 */
export function AttentionBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { workspaceId } = usePanelBlockHost();
  const workViews = use(WorkViewsContext);
  const ids = uniqueSessionIds(block.sessions);
  const reads = useSessionDetails(ids);
  const sessions = reads.map((read, index) => panelBoundSession(read, workspaceId, ids[index]));
  // Asks answered here leave at once, before the session read model catches up.
  const [resolved, setResolved] = useState<ReadonlySet<string>>(() => new Set());
  const markResolved = (id: string) => setResolved(previous => new Set(previous).add(id));

  const asks = panelAttentionAsks(sessions, resolved);
  const items = block.items ?? [];
  const unavailable = sessions.filter(session => session.kind === "unavailable").length;
  const loading = sessions.some(session => session.kind === "loading");
  const total = asks.length + items.length;

  if (total === 0 && loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="panel-attention-block">
        <Skeleton className="h-24 w-full rounded-lg" />
      </div>
    );
  }
  if (total === 0 && unavailable === 0) {
    return (
      <p className="m-0 py-1 text-meta text-muted-foreground" data-slot="panel-attention-block">
        {m.panels_nothing_needs_your_input_right_now({}, { locale })}
      </p>
    );
  }
  const countLabel = (index: number) =>
    total > 1 ? m.panels_value_of_total({ value: index + 1, total }, { locale }) : null;
  return (
    <div
      className={cn("flex min-w-0 flex-col gap-2.5", workViews && "gap-2")}
      data-slot="panel-attention-block"
    >
      {workViews && block.title && total > 0 ? (
        <div className="flex items-center gap-2 text-warning">
          <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0" />
          <Eyebrow className="text-warning">{block.title}</Eyebrow>
          <span className="text-meta tabular-nums">{total.toLocaleString(locale)}</span>
          <span aria-hidden="true" className="h-px flex-1 bg-warning/20" />
        </div>
      ) : null}
      {asks.map((entry, index) => (
        <AttentionSessionAsk
          countLabel={countLabel(index)}
          entry={entry}
          first={index === 0}
          key={entry.ask.interaction_id}
          onResolved={() => markResolved(entry.ask.interaction_id)}
        />
      ))}
      {panelKeyedEntries(items, item =>
        item.id ? `id:${item.id}` : `text:${item.text ?? ""}`
      ).map(({ entry, key }, index) => (
        <AttentionProgramItem first={asks.length === 0 && index === 0} item={entry} key={key} />
      ))}
      {unavailable > 0 ? <UnavailableSessions count={unavailable} /> : null}
    </div>
  );
}
