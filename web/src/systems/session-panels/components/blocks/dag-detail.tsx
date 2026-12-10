import { Button, buttonVariants, Disclosure, MonoId, StateGlyph } from "@compozy/ui";
import { ArrowRight, RotateCcw, X } from "@compozy/ui/icons";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { PanelDagModel } from "../../lib/panel-dag-layout";
import { panelVizLink } from "../../lib/panel-viz-adapters";
import { DAG_STATUS_WORD, dagGlyphState, spanStatus } from "../../lib/panel-viz-status";
import type { PanelNode } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizLinkScope } from "./panel-viz-parts";

const CHIP =
  "rounded-sm bg-surface-2 px-2 py-0.5 text-xs font-medium text-fg outline-none transition-colors duration-fast hover:bg-selected focus-visible:shadow-focus-ring";

function NeighborChips({
  label,
  nodes,
  onSelect,
}: {
  label: string;
  nodes: readonly PanelNode[];
  onSelect: (id: string) => void;
}) {
  if (nodes.length === 0) return null;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <span>{label}</span>
      {nodes.map(node => (
        <button className={CHIP} key={node.id} onClick={() => onSelect(node.id)} type="button">
          {node.title}
        </button>
      ))}
    </span>
  );
}

function NodeNavigation({ node }: { node: PanelNode }) {
  const { onOpenSession } = usePanelBlockHost();
  const link = panelVizLink(node.link);
  if (link) {
    return (
      <PanelVizLinkScope>
        <a
          className={buttonVariants({ size: "xs", variant: "quiet" })}
          href={link.href}
          rel={link.external ? "noreferrer" : undefined}
          target={link.external ? "_blank" : undefined}
        >
          <span>{link.label}</span>
          <ArrowRight aria-hidden="true" className="size-3" />
        </a>
      </PanelVizLinkScope>
    );
  }
  const sessionId = node.session_id;
  if (!sessionId || !onOpenSession) return null;
  return (
    <Button onClick={() => onOpenSession(sessionId)} size="xs" type="button" variant="quiet">
      <span>Open session</span>
      <ArrowRight aria-hidden="true" className="size-3" />
    </Button>
  );
}

/**
 * The selected node: plain status, group and neighbors on the surface; the id, owner and meta
 * fold under Technical details (`_uiux.md` S1 progressive disclosure).
 */
export function PanelDagDetail({
  node,
  model,
  onSelect,
  onClose,
}: {
  node: PanelNode;
  model: PanelDagModel;
  onSelect: (id: string) => void;
  onClose: () => void;
}) {
  const status = spanStatus(node.status);
  const byId = new Map(model.nodes.map(item => [item.id, item]));
  const waitsOn: PanelNode[] = [];
  const unblocks: PanelNode[] = [];
  for (const link of model.links) {
    const from = byId.get(link.from);
    const to = byId.get(link.to);
    if (link.to === node.id && from) waitsOn.push(from);
    if (link.from === node.id && to) unblocks.push(to);
  }
  const returns = node.badge ?? 0;
  return (
    <section
      aria-label={`${node.title} details`}
      className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4"
      data-slot="panel-dag-detail"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <StateGlyph size="sm" state={dagGlyphState(status)} still={status !== "running"} />
            <span className="font-medium text-fg-2">{DAG_STATUS_WORD[status]}</span>
            {node.group ? (
              <>
                <span aria-hidden="true" className="text-faint">
                  ·
                </span>
                <span>{node.group}</span>
              </>
            ) : null}
            {model.critical.has(node.id) ? (
              <span className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs text-muted-foreground">
                Key path
              </span>
            ) : null}
            {returns > 0 ? (
              <span className="inline-flex items-center gap-1 tabular-nums">
                <RotateCcw aria-hidden="true" className="size-3" />
                {returns === 1 ? "1 fix" : `${returns} fixes`}
              </span>
            ) : null}
          </div>
          <h3 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            {node.title}
          </h3>
        </div>
        <Button
          aria-label={`Close ${node.title} details`}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {node.detail ? (
        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">{node.detail}</p>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2.5 text-xs text-subtle">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <NeighborChips label="Waits on" nodes={waitsOn} onSelect={onSelect} />
          <NeighborChips label="Unblocks" nodes={unblocks} onSelect={onSelect} />
        </div>
        <NodeNavigation node={node} />
      </div>
      <Disclosure label="Technical details" size="sm" variant="inline">
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 text-meta">
          <dt className="text-subtle">ID</dt>
          <dd className="m-0 text-fg">
            <MonoId preserveCase value={node.id} />
          </dd>
          {node.owner ? (
            <>
              <dt className="text-subtle">Owner</dt>
              <dd className="m-0 flex min-w-0 items-center gap-1.5 text-fg">
                <PanelMemberAvatar name={node.owner} size={16} />
                <span className="truncate">{node.owner}</span>
              </dd>
            </>
          ) : null}
          {node.subtitle ? (
            <>
              <dt className="text-subtle">Summary</dt>
              <dd className="m-0 text-fg">{node.subtitle}</dd>
            </>
          ) : null}
        </dl>
      </Disclosure>
    </section>
  );
}
