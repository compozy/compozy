import { Button, Disclosure, MonoId, StateGlyph, cn, toast } from "@compozy/ui";
import { ArrowRight, GitBranch, RotateCcw, X } from "@compozy/ui/icons";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { sliceStateToCriticalStatus } from "../spec-cycle-shared/fixtures/snapshots";
import { formatCompactDuration } from "../spec-cycle-shared/fixtures/time-duration";
import type { SpecSlice, SpecSliceLayer } from "../spec-cycle-shared/model";

const STATE_WORD: Record<SpecSlice["state"], string> = {
  proposed: "Planned",
  queued: "Up next",
  running: "Building",
  waiting: "Waiting",
  blocked: "Paused",
  conflict: "Needs a choice",
  integrating: "Combining",
  integrated: "Done",
  failed: "Stopped",
};

const LAYER_WORD: Record<SpecSliceLayer, string> = {
  backend: "Backend",
  frontend: "Interface",
  docs: "Guide",
};

export interface SliceDetailCardProps {
  slice: SpecSlice;
  allSlices: readonly SpecSlice[];
  isCritical: boolean;
  onSelectSlice: (id: string) => void;
  onClose: () => void;
}

/**
 * Selected part inspection card: plain status, scope, and neighbor links on the surface;
 * slice ID, spec references, worktree, commits, and model tucked inside `Technical details`.
 */
export function SliceDetailCard({
  slice,
  allSlices,
  isCritical,
  onSelectSlice,
  onClose,
}: SliceDetailCardProps) {
  const byId = new Map(allSlices.map(item => [item.id, item]));
  const waitsOn = slice.dependsOn
    .map(depId => byId.get(depId))
    .filter((item): item is SpecSlice => Boolean(item));
  const unblocks = allSlices.filter(other => other.dependsOn.includes(slice.id));
  const glyph = sliceStateToCriticalStatus(slice.state);
  const glyphState = glyph === "waiting" ? "delegated" : glyph;

  return (
    <section
      aria-label={`${slice.scope} details`}
      className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4"
      data-slot="slice-detail-card"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <StateGlyph size="sm" state={glyphState} still={slice.state !== "running"} />
            <span className="font-medium text-fg-2">{STATE_WORD[slice.state]}</span>
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
            <span>{LAYER_WORD[slice.layer]}</span>
            {isCritical ? (
              <span className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs text-muted-foreground">
                Key path
              </span>
            ) : null}
            {slice.sendBacks > 0 ? (
              <span className="inline-flex items-center gap-1 text-muted-foreground tabular-nums">
                <RotateCcw aria-hidden="true" className="size-3" />
                {slice.sendBacks === 1 ? "1 fix" : `${slice.sendBacks} fixes`}
              </span>
            ) : null}
          </div>
          <h3 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            {slice.scope}
          </h3>
        </div>
        <Button
          aria-label="Close part details"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>

      <p className="m-0 text-small-body leading-relaxed text-muted-foreground">
        {slice.statusLine}
      </p>

      {waitsOn.length > 0 || unblocks.length > 0 || slice.sessionId ? (
        <div className="flex flex-wrap items-center justify-between gap-2.5 text-xs text-subtle">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            {waitsOn.length > 0 ? (
              <span className="inline-flex flex-wrap items-center gap-1.5">
                <span>Waits on</span>
                {waitsOn.map(dep => (
                  <button
                    className={cn(
                      "rounded-sm bg-surface-2 px-2 py-0.5 text-xs font-medium text-fg",
                      "outline-none transition-colors duration-fast hover:bg-selected focus-visible:shadow-focus-ring"
                    )}
                    key={dep.id}
                    onClick={() => onSelectSlice(dep.id)}
                    type="button"
                  >
                    {dep.shortScope}
                  </button>
                ))}
              </span>
            ) : null}
            {unblocks.length > 0 ? (
              <span className="inline-flex flex-wrap items-center gap-1.5">
                <span>Unblocks</span>
                {unblocks.map(next => (
                  <button
                    className={cn(
                      "rounded-sm bg-surface-2 px-2 py-0.5 text-xs font-medium text-fg",
                      "outline-none transition-colors duration-fast hover:bg-selected focus-visible:shadow-focus-ring"
                    )}
                    key={next.id}
                    onClick={() => onSelectSlice(next.id)}
                    type="button"
                  >
                    {next.shortScope}
                  </button>
                ))}
              </span>
            ) : null}
          </div>

          {slice.sessionId ? (
            <Button
              onClick={() => toast(`Opened builder session for ${slice.shortScope}.`)}
              size="xs"
              type="button"
              variant="quiet"
            >
              <span>Open session</span>
              <ArrowRight aria-hidden="true" className="size-3" />
            </Button>
          ) : null}
        </div>
      ) : null}

      <Disclosure label="Technical details" size="sm" variant="inline">
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 text-meta">
          <dt className="text-subtle">Slice ID</dt>
          <dd className="m-0 text-fg">
            <MonoId preserveCase value={slice.id} />
          </dd>

          <dt className="text-subtle">Spec refs</dt>
          <dd className="m-0 flex flex-wrap gap-1.5">
            {slice.specRefs.map(ref => (
              <MonoId
                className="rounded-xs bg-surface-2 px-1.5 py-0.5 text-fg"
                key={ref}
                preserveCase
                value={ref}
              />
            ))}
          </dd>

          <dt className="text-subtle">Builder</dt>
          <dd className="m-0 flex items-center gap-1.5 text-fg">
            {slice.implementerName ? (
              <>
                <AgentAvatar
                  appearance={{ avatar: "generated", seed: slice.implementerName }}
                  label={slice.scope}
                  quietIdle
                  size={16}
                  still
                />
                <span className="truncate">{slice.model ?? slice.implementerName}</span>
              </>
            ) : (
              <span className="text-subtle">Not started yet</span>
            )}
          </dd>

          <dt className="text-subtle">Worktree</dt>
          <dd className="m-0 flex flex-wrap items-center gap-1.5 text-fg">
            {slice.worktree ? (
              <>
                <GitBranch aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                <MonoId value={slice.worktree} />
                {slice.sourceHead ? (
                  <MonoId className="text-subtle" value={slice.sourceHead} />
                ) : null}
              </>
            ) : (
              <span className="text-subtle">Not created yet</span>
            )}
          </dd>

          <dt className="text-subtle">Landed commit</dt>
          <dd className="m-0 flex flex-wrap items-center gap-1.5 text-fg tabular-nums">
            {slice.integratedCommit ? (
              <MonoId className="font-medium text-fg-strong" value={slice.integratedCommit} />
            ) : (
              <span className="text-subtle">Not landed yet</span>
            )}
            {!slice.estimatedSlot ? (
              <span className="text-subtle">· {formatCompactDuration(slice.durationMs)}</span>
            ) : null}
          </dd>
        </dl>
      </Disclosure>
    </section>
  );
}
