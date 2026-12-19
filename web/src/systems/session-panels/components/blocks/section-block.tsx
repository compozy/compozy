import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, Disclosure, Dock, Eyebrow, HelpTip, StateGlyph, Time } from "@compozy/ui";
import { ChevronRight } from "@compozy/ui/icons";
import { use, useState, type ReactNode } from "react";

import { PanelSectionContext } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { panelSignalTone } from "../../lib/panel-format";
import { panelNoticeGlyph } from "../../lib/panel-viz-status";
import type { PanelBlock } from "../../types";
import { assignmentTotals } from "../overview/assignment-counts";
import { AssignmentLinks, AssignmentSummary } from "../overview/assignment-summary";
import { WorkProgressContext, WorkViewsContext } from "../overview/work-views";

/** The `(?)` beside a section title: the section's `hint`. */
function SectionHelp({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  if (!block.hint) return null;
  const title = block.title ?? "";
  return (
    <HelpTip
      label={
        title
          ? m.panels_about_value({ value: title.toLowerCase() }, { locale })
          : m.panels_about_this_section({}, { locale })
      }
    >
      {block.hint}
    </HelpTip>
  );
}

/** Children of a section, one section level deeper. */
function SectionChildren({ block, card }: { block: PanelBlock; card: boolean }) {
  const { renderBlocks } = usePanelBlockHost();
  const { depth } = use(PanelSectionContext);
  return (
    <PanelSectionContext value={{ depth: depth + 1, card }}>
      {renderBlocks(block.blocks)}
    </PanelSectionContext>
  );
}

/**
 * A section with a `tone` is a notice card: the title as a quiet heading, then a framed card
 * with a kind line (glyph, `label`, the first `time` span), the `subtitle` as the card title
 * and the children as its body. An `attention` tone draws on the decision dock surface.
 */
function NoticeCardSection({ block }: { block: PanelBlock }) {
  const glyph = panelNoticeGlyph(block);
  const since = block.spans?.find(span => span.type === "time")?.text;
  const attention = panelSignalTone(block.tone) === "attention";
  const head = (
    <div className="flex flex-col gap-1.5">
      {block.label || since ? (
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <StateGlyph aria-hidden="true" size="sm" state={glyph} still={glyph !== "running"} />
          {block.label ? (
            <span className="truncate font-medium text-muted-foreground">{block.label}</span>
          ) : null}
          {since ? <Time className="ml-auto shrink-0 text-xs text-subtle" iso={since} /> : null}
        </div>
      ) : null}
      {block.subtitle ? (
        <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
          {block.subtitle}
        </h4>
      ) : null}
    </div>
  );
  const body = (
    <div className="flex min-w-0 flex-col gap-3">
      <SectionChildren block={block} card />
    </div>
  );
  return (
    <section
      aria-label={block.title || block.subtitle}
      className="flex min-w-0 flex-col gap-3"
      data-slot="panel-section-block"
      data-variant="notice"
    >
      {block.title ? (
        <div className="flex items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-muted-foreground">{block.title}</h3>
          <SectionHelp block={block} />
        </div>
      ) : null}
      {attention ? (
        <Dock className="gap-3.5 p-4">
          {head}
          {body}
        </Dock>
      ) : (
        <div className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4">
          {head}
          {body}
        </div>
      )}
    </section>
  );
}

/**
 * A collapsed section as a disclosure: framed with its `subtitle` as a right-aligned hint at the
 * tab root, a quiet inline toggle inside a notice card.
 */
function DisclosureSection({ block, framed }: { block: PanelBlock; framed: boolean }) {
  const label: ReactNode = framed ? (
    <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
      <span className="text-small-body font-medium text-fg-2">{block.title}</span>
      {block.subtitle ? (
        <span className="truncate text-xs font-normal text-subtle">{block.subtitle}</span>
      ) : null}
    </span>
  ) : (
    block.title
  );
  return (
    <div data-slot="panel-section-block" data-variant={framed ? "framed" : "inline"}>
      <Disclosure label={label} size={framed ? "md" : "sm"} variant={framed ? "framed" : "inline"}>
        <div className={cn("flex min-w-0 flex-col gap-2 text-meta", framed && "p-4")}>
          <SectionChildren block={block} card={false} />
        </div>
      </Disclosure>
    </div>
  );
}

type SectionKind = "assignments" | "group" | "plain";

function sectionKind(id: string | undefined, depth: number): SectionKind {
  if (depth === 0 && id === "assignments") return "assignments";
  if (depth === 1 && id?.startsWith("group-")) return "group";
  return "plain";
}

function PlainSectionHeading({
  block,
  kind,
  total,
  collapsed,
  onToggle,
}: {
  block: PanelBlock;
  kind: SectionKind;
  total?: number;
  collapsed: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  if (!block.title) return null;
  const assignments = kind === "assignments";
  const group = kind === "group";
  return (
    <div className="flex items-center gap-1">
      <button
        aria-expanded={!collapsed}
        className="group flex min-w-0 flex-1 items-center gap-1.5 rounded-sm text-left outline-none focus-visible:shadow-focus-ring"
        onClick={onToggle}
        type="button"
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
            !collapsed && "rotate-90"
          )}
        />
        {assignments || group ? (
          <span
            className={cn(
              "min-w-0 text-small-body font-medium text-fg-strong [overflow-wrap:anywhere]",
              assignments && "text-item-title font-semibold"
            )}
          >
            {block.title}
          </span>
        ) : (
          <Eyebrow className="text-muted-foreground group-hover:text-fg">{block.title}</Eyebrow>
        )}
        {total !== undefined ? (
          <span className="text-meta text-muted-foreground tabular-nums">
            {total.toLocaleString(locale)}
          </span>
        ) : null}
        {block.subtitle ? (
          <span
            className={cn(
              "ml-auto text-micro text-subtle",
              group && "text-right text-meta text-muted-foreground tabular-nums"
            )}
          >
            {block.subtitle}
          </span>
        ) : null}
      </button>
      <SectionHelp block={block} />
      {assignments ? <AssignmentLinks /> : null}
    </div>
  );
}

/** A titled section with a flat hairline heading that folds its children. */
function PlainSection({ block }: { block: PanelBlock }) {
  const [collapsed, setCollapsed] = useState(Boolean(block.collapsed));
  const views = use(WorkViewsContext);
  const { depth } = use(PanelSectionContext);
  const kind = views ? sectionKind(block.id, depth) : "plain";
  const assignments = kind === "assignments";
  const group = kind === "group";
  const totals = assignments ? assignmentTotals(block) : null;
  return (
    <section
      className={cn(
        "flex min-w-0 flex-col gap-1.5 border-t border-line-soft pt-2.5 first:border-t-0 first:pt-0",
        assignments && "gap-3 pt-4",
        group && "gap-2 pt-3"
      )}
      data-slot="panel-section-block"
    >
      <PlainSectionHeading
        block={block}
        kind={kind}
        total={totals?.total}
        collapsed={collapsed}
        onToggle={() => setCollapsed(previous => !previous)}
      />
      {collapsed ? null : (
        <div className={cn("flex min-w-0 flex-col gap-2", assignments && "gap-4")}>
          {totals ? <AssignmentSummary counts={totals} /> : null}
          <WorkProgressContext value={group ? "assignment" : null}>
            <SectionChildren block={block} card={false} />
          </WorkProgressContext>
        </div>
      )}
    </section>
  );
}

/**
 * `section`: three looks from v1 fields. A `tone` makes a notice card. A `collapsed` section
 * reads as a disclosure: framed at the tab root, inline inside a card. Any other section is a
 * flat hairline group whose title folds it. `hint` adds a `(?)` beside the title.
 */
export function SectionBlock({ block }: { block: PanelBlock }) {
  const { depth, card } = use(PanelSectionContext);
  if (block.tone) return <NoticeCardSection block={block} />;
  if (block.collapsed && block.title && (depth === 0 || card)) {
    return <DisclosureSection block={block} framed={depth === 0 && !card} />;
  }
  return <PlainSection block={block} />;
}
