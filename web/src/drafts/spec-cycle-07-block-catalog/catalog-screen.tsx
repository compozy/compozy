import { useState } from "react";

import { Disclosure, HelpTip, MonoId, PillGroup } from "@compozy/ui";

import { SessionPanelFrame } from "@/systems/session-panels/components/session-panel-frame";

import { RUNNING_SPEC } from "../spec-cycle-shared/fixtures/snapshots";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import {
  BLOCK_CATALOG_ENTRIES,
  type BlockCatalogEntry,
  type CatalogFilter,
} from "./catalog-entries";

const MODE_ITEMS = [
  { value: "live", label: "Live" },
  { value: "fallback", label: "Fallback" },
] as const;

function CatalogSection({ entry }: { entry: BlockCatalogEntry }) {
  const [mode, setMode] = useState<"live" | "fallback">("live");

  return (
    <article className="flex flex-col gap-3.5" data-block-kind={entry.id}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-fg-strong">{entry.title}</h3>
          <HelpTip label={`About ${entry.title}`}>{entry.description}</HelpTip>
        </div>

        <PillGroup
          aria-label={`Preview mode for ${entry.title}`}
          items={MODE_ITEMS}
          onChange={next => setMode(next as "live" | "fallback")}
          size="sm"
          value={mode}
        />
      </div>

      <div>{mode === "live" ? entry.renderLive() : entry.renderFallback()}</div>

      <Disclosure label="Wire schema & technical notes" size="sm" variant="inline">
        <div className="flex flex-col gap-2.5">
          <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-xs text-muted-foreground">
            <dt className="text-subtle">Block kind</dt>
            <dd className="m-0 text-fg">
              <MonoId value={entry.kind} />
            </dd>
            <dt className="text-subtle">Component</dt>
            <dd className="m-0 text-fg">{entry.componentName}</dd>
            <dt className="text-subtle">Fallback</dt>
            <dd className="m-0 text-fg">
              <MonoId value={entry.fallbackKind} />
            </dd>
            <dt className="text-subtle">AffectUI source</dt>
            <dd className="m-0 text-fg">{entry.affectuiSource}</dd>
          </dl>
          <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas-soft px-3 py-2.5 font-mono text-xs leading-relaxed text-fg">
            {entry.schemaJson}
          </pre>
        </div>
      </Disclosure>
    </article>
  );
}

/**
 * ADR-006 v2 Block Catalog (`spec-cycle-07-block-catalog`): showcases every reusable generic
 * block with a Live / Fallback toggle and collapsed Level 3 wire schema notes.
 */
export function BlockCatalogScreen({ filter }: { filter: CatalogFilter }) {
  const [panelOpen, setPanelOpen] = useState(true);
  const entries = BLOCK_CATALOG_ENTRIES.filter(entry => entry.groups.includes(filter));

  return (
    <SpecWindow
      onPanelOpenChange={setPanelOpen}
      panel={
        <SessionPanelFrame
          header={
            <div className="flex items-center justify-between gap-3 bg-canvas px-5 py-3">
              <div className="flex min-w-0 items-center gap-1">
                <span className="truncate text-item-title font-medium text-fg-strong">
                  Reusable visual blocks
                </span>
                <HelpTip label="About reusable visual blocks">
                  Every block is product-agnostic and falls back to an existing v1 block when an
                  older host renders it.
                </HelpTip>
              </div>
              <span className="shrink-0 text-xs text-subtle tabular-nums">
                {entries.length} {entries.length === 1 ? "block" : "blocks"}
              </span>
            </div>
          }
          icon="list-checks"
          onClose={() => setPanelOpen(false)}
          title="Block Catalog"
        >
          <div
            className="@container/spec-catalog flex flex-col gap-8 px-4 py-5 @min-[26rem]/spec-catalog:px-6"
            data-testid="spec-catalog-body"
          >
            <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-catalog-story">
              Reusable visual blocks available to any session panel. Switch any preview to compare
              its live view with its plain fallback.
            </p>

            {entries.map(entry => (
              <CatalogSection entry={entry} key={entry.id} />
            ))}
          </div>
        </SessionPanelFrame>
      }
      panelOpen={panelOpen}
      snapshot={RUNNING_SPEC}
    />
  );
}
