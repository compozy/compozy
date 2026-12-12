import { Button, Disclosure, Dock, MonoId, toast } from "@compozy/ui";
import { ArrowRight, ArrowUpRight, MessageSquare } from "@compozy/ui/icons";

import type { SpecAttentionItem, SpecSlice, SpecSliceLayer } from "./model";

export interface AttentionBodyProps {
  item: SpecAttentionItem;
  slices: readonly SpecSlice[];
  prNumber?: number;
}

const PLAIN_LAYER: Record<SpecSliceLayer, string> = {
  backend: "Backend",
  frontend: "Interface",
  docs: "Guide",
};

function summarizePlanLayers(slices: readonly SpecSlice[]): string {
  const backend = slices.filter(s => s.layer === "backend").length;
  const frontend = slices.filter(s => s.layer === "frontend").length;
  const docs = slices.filter(s => s.layer === "docs").length;
  const parts: string[] = [];
  if (backend > 0) parts.push(`${backend} backend`);
  if (frontend > 0) parts.push(`${frontend} interface`);
  if (docs > 0) parts.push(docs === 1 ? "1 guide" : `${docs} guides`);
  return parts.join(", ");
}

function ReplyInChatNote() {
  return (
    <p className="m-0 inline-flex items-center gap-1.5 text-meta font-medium text-fg-2">
      <MessageSquare aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
      <span>Reply in the chat to continue.</span>
    </p>
  );
}

function PlanAcceptanceBody({ item, slices }: AttentionBodyProps) {
  const breakdown = summarizePlanLayers(slices);

  return (
    <>
      <Dock.Body className="text-small-body leading-relaxed text-muted-foreground">
        {item.why}
      </Dock.Body>

      {breakdown ? <p className="m-0 text-meta text-fg-2">Includes {breakdown}.</p> : null}

      {slices.length > 0 ? (
        <ul
          aria-label="Proposed parts"
          className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-md border border-line-soft bg-canvas p-0"
          data-slot="plan-parts-preview"
        >
          {slices.map(slice => (
            <li
              className="flex items-baseline justify-between gap-3 px-3 py-2 text-small-body"
              key={slice.id}
            >
              <span className="min-w-0 flex-1 text-fg">{slice.scope}</span>
              <span className="shrink-0 text-xs text-subtle">{PLAIN_LAYER[slice.layer]}</span>
            </li>
          ))}
        </ul>
      ) : null}

      <ReplyInChatNote />
    </>
  );
}

function BlockerPartRefs({ sliceId, unblocks }: { sliceId?: string; unblocks: readonly string[] }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-muted-foreground">
      {sliceId ? (
        <span className="inline-flex items-center gap-1.5">
          <span>Part</span>
          <MonoId
            className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-fg"
            preserveCase
            value={sliceId}
          />
        </span>
      ) : null}
      {unblocks.length > 0 ? (
        <span className="inline-flex flex-wrap items-center gap-1.5">
          <span>Waiting parts</span>
          {unblocks.map(id => (
            <MonoId
              className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-fg"
              key={id}
              preserveCase
              value={id}
            />
          ))}
        </span>
      ) : null}
    </div>
  );
}

/** Collapsed blocker facts: the raw excerpt, the blocked part and the parts waiting on it. */
function BlockerTechnicalDetails({ item }: { item: SpecAttentionItem }) {
  const unblocks = item.unblocks ?? [];
  const hasPartRefs = Boolean(item.sliceId) || unblocks.length > 0;
  if (!item.excerpt && !hasPartRefs) return null;

  return (
    <Disclosure label="Technical details" size="sm" variant="inline">
      <div className="flex flex-col gap-2.5">
        {item.excerpt ? (
          <Dock.Pre className="overflow-x-auto px-3 py-2 text-xs leading-relaxed whitespace-pre-wrap">
            {item.excerpt}
          </Dock.Pre>
        ) : null}
        {hasPartRefs ? <BlockerPartRefs sliceId={item.sliceId} unblocks={unblocks} /> : null}
      </div>
    </Disclosure>
  );
}

function BlockedChildBody({ item }: AttentionBodyProps) {
  return (
    <>
      <Dock.Body className="text-small-body leading-relaxed text-muted-foreground">
        {item.why}
      </Dock.Body>

      <BlockerTechnicalDetails item={item} />

      <div className="flex flex-wrap items-center justify-between gap-2.5 pt-0.5">
        <ReplyInChatNote />
        {item.linkLabel ? (
          <Button
            onClick={() => toast.message("Opened builder session.")}
            size="xs"
            type="button"
            variant="secondary"
          >
            <span>{item.linkLabel}</span>
            <ArrowRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null}
      </div>
    </>
  );
}

function MergeReadyBody({ item, prNumber }: AttentionBodyProps) {
  return (
    <>
      <Dock.Body className="text-small-body leading-relaxed text-muted-foreground">
        {item.why}
      </Dock.Body>

      <div className="flex flex-wrap items-center justify-between gap-2.5 pt-0.5">
        <ReplyInChatNote />
        {item.linkLabel && prNumber ? (
          <Button
            onClick={() => toast.message(`Opened pull request #${prNumber}.`)}
            size="sm"
            type="button"
            variant="secondary"
          >
            <span>{item.linkLabel}</span>
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
          </Button>
        ) : null}
      </div>
    </>
  );
}

/** Read-only body for the three real operator wait cases (plan, child blocker, merge). */
export function SpecAttentionBody(props: AttentionBodyProps) {
  if (props.item.kind === "plan_acceptance") {
    return <PlanAcceptanceBody {...props} />;
  }
  if (props.item.kind === "merge_ready") {
    return <MergeReadyBody {...props} />;
  }
  return <BlockedChildBody {...props} />;
}
