import { StateGlyph } from "@compozy/ui";

import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";

const NOOP = () => undefined;

/** Production sessions toolbar rendered inert in fixture drafts. */
export function InertSpecSessionToolbar({ testIdPrefix }: { testIdPrefix: string }) {
  return (
    <SessionListToolbar
      foldAll={null}
      groupBy="project"
      groupByOptions={["none", "project"]}
      onFoldAllChange={NOOP}
      onGroupByChange={NOOP}
      onNewFolder={NOOP}
      onNewSession={NOOP}
      onShelfChange={NOOP}
      onShowAutomationChange={NOOP}
      onShowEmptyProjectsChange={NOOP}
      onSortChange={NOOP}
      shelf="active"
      showAutomation={false}
      showEmptyProjects={false}
      sort="created"
      testIdPrefix={testIdPrefix}
    />
  );
}

/** Plural-correct rail totals footer in tabular sans. */
export function SpecRailTotals({
  testId,
  needsYou,
  working,
  idle,
}: {
  testId: string;
  needsYou: number;
  working: number;
  idle: number;
}) {
  const items = [
    {
      key: "needsYou",
      count: needsYou,
      label: needsYou === 1 ? "needs you" : "need you",
      glyph: "attention" as const,
    },
    { key: "working", count: working, label: "working", glyph: "running" as const },
    { key: "idle", count: idle, label: "idle", glyph: "idle" as const },
  ].filter(item => item.count > 0);

  if (items.length === 0) return null;
  return (
    <footer
      aria-label="Session totals"
      className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-4 py-2 text-micro text-subtle tabular-nums"
      data-testid={testId}
    >
      {items.map(item => (
        <span className="flex items-center gap-1.5" key={item.key}>
          <StateGlyph size="sm" state={item.glyph} still />
          <span>
            <span className="font-medium text-muted-foreground">{item.count}</span> {item.label}
          </span>
        </span>
      ))}
    </footer>
  );
}
