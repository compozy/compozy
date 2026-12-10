/**
 * Shared chrome for the draft session rails: the production sessions toolbar in a fixed,
 * inert state, and a plural-correct totals footer.
 */
import { StateGlyph } from "@compozy/ui";

import { SessionListToolbar } from "@/systems/session/components/session-list/session-list-toolbar";

/** Production sessions toolbar in a fixed, inert state (drafts never reach the network). */
export function InertSessionListToolbar({ testIdPrefix }: { testIdPrefix: string }) {
  return (
    <SessionListToolbar
      foldAll={null}
      groupBy="project"
      groupByOptions={["none", "project"]}
      onFoldAllChange={() => undefined}
      onGroupByChange={() => undefined}
      onNewFolder={() => undefined}
      onNewSession={() => undefined}
      onShelfChange={() => undefined}
      onShowAutomationChange={() => undefined}
      onShowEmptyProjectsChange={() => undefined}
      onSortChange={() => undefined}
      shelf="active"
      showAutomation={false}
      showEmptyProjects={false}
      sort="created"
      testIdPrefix={testIdPrefix}
    />
  );
}

/**
 * Plural-correct rail footer using normal tabular sans
 * (production `SessionListTotals` hardcodes singular and mono).
 */
export function RailTotals({
  testId,
  needsYou,
  working,
  idle,
  itemTestIds = false,
}: {
  testId: string;
  needsYou: number;
  working: number;
  idle: number;
  /** Adds a `${testId}-${key}` test id to each total. */
  itemTestIds?: boolean;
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
        <span
          className="flex items-center gap-1.5"
          data-testid={itemTestIds ? `${testId}-${item.key}` : undefined}
          key={item.key}
        >
          <StateGlyph size="sm" state={item.glyph} still />
          <span>
            <span className="font-medium text-muted-foreground">{item.count}</span> {item.label}
          </span>
        </span>
      ))}
    </footer>
  );
}
