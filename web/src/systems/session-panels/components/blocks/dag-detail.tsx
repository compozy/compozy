import { Button, buttonVariants, Disclosure, MonoId, StateGlyph } from "@compozy/ui";
import { ArrowRight, RotateCcw, X } from "@compozy/ui/icons";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { PanelDagModel } from "../../lib/panel-dag-layout";
import { panelShortName } from "../../lib/panel-format";
import { panelVizLink } from "../../lib/panel-viz-adapters";
import { DAG_STATUS_WORD, dagGlyphState, spanStatus } from "../../lib/panel-viz-status";
import type { PanelNode } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizLink } from "./panel-viz-parts";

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
        <button
          className={CHIP}
          key={node.id}
          onClick={() => onSelect(node.id)}
          title={node.title}
          type="button"
        >
          {panelShortName(node)}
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
      <PanelVizLink className={buttonVariants({ size: "xs", variant: "quiet" })} link={link}>
        <span>{link.label}</span>
        <ArrowRight aria-hidden="true" className="size-3" />
      </PanelVizLink>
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

/** The selected node's neighbors: the nodes it waits on and the nodes it unblocks. */
function dagNeighbors(node: PanelNode, model: PanelDagModel) {
  const byId = new Map(model.nodes.map(item => [item.id, item]));
  const waitsOn: PanelNode[] = [];
  const unblocks: PanelNode[] = [];
  for (const link of model.links) {
    const from = byId.get(link.from);
    const to = byId.get(link.to);
    if (link.to === node.id && from) waitsOn.push(from);
    if (link.from === node.id && to) unblocks.push(to);
  }
  return { waitsOn, unblocks };
}

/** Status word, group, key-path mark and fix count above the node title. */
function DagDetailFacts({ node, critical }: { node: PanelNode; critical: boolean }) {
  const status = spanStatus(node.status);
  const returns = node.badge ?? 0;
  return (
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
      {critical ? (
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
  );
}

/** One technical fact row; an empty value draws nothing. */
function TechnicalFact({ label, value }: { label: string; value: string | undefined }) {
  if (!value) return null;
  return (
    <>
      <dt className="text-subtle">{label}</dt>
      <dd className="m-0 min-w-0 break-words text-fg">{value}</dd>
    </>
  );
}

/**
 * The id, owner, meta and detail, folded under Technical details. Producers put worktrees, commit
 * hashes and slice ids in `meta` and `detail`, so they never sit on the plain surface.
 */
function DagDetailTechnical({ node }: { node: PanelNode }) {
  return (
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
        <TechnicalFact label="Meta" value={node.meta} />
        <TechnicalFact label="Details" value={node.detail} />
      </dl>
    </Disclosure>
  );
}

/**
 * The selected node: plain status, group, full name, summary (`subtitle`) and neighbors on the
 * surface; the id, owner, meta and detail fold under Technical details (`_uiux.md` S1 progressive
 * disclosure).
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
  const { waitsOn, unblocks } = dagNeighbors(node, model);
  const name = panelShortName(node);
  return (
    <section
      aria-label={`${name} details`}
      className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4"
      data-slot="panel-dag-detail"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <DagDetailFacts critical={model.critical.has(node.id)} node={node} />
          <h3 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            {node.title}
          </h3>
        </div>
        <Button
          aria-label={`Close ${name} details`}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {node.subtitle ? (
        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">{node.subtitle}</p>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2.5 text-xs text-subtle">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <NeighborChips label="Waits on" nodes={waitsOn} onSelect={onSelect} />
          <NeighborChips label="Unblocks" nodes={unblocks} onSelect={onSelect} />
        </div>
        <NodeNavigation node={node} />
      </div>
      <DagDetailTechnical node={node} />
    </section>
  );
}
