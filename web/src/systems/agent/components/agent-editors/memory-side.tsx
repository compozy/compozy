import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S9's right column: how full memory is, and history. */
import { History } from "@compozy/ui/icons";

import { Button, StackedProgress, StatusDot, Timeline, TimelineEvent, cn } from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import type { MemoryFullness } from "../../lib/agent-memory-notes";
import { EditorCard } from "./rich-controls";

const FULLNESS_COPY = (locale: Locale): Record<MemoryFullness, string> => ({
  get fine() {
    return m.agent_editors_plenty_of_room({}, { locale });
  },
  get almost() {
    return m.agent_editors_when_it_fills_up_the_oldest_learned_notes({}, { locale });
  },
  get full() {
    return m.agent_editors_its_all_notes_you_wrote_so_nothing_can({}, { locale });
  },
});

const FULLNESS_TONE = {
  fine: { learned: "neutral", learnedDot: "faint", yours: "info", text: "text-fg" },
  almost: { learned: "warning", learnedDot: "warning", yours: "info", text: "text-warning" },
  full: {
    learned: "destructive",
    learnedDot: "destructive",
    yours: "destructive",
    text: "text-destructive",
  },
} as const satisfies Record<MemoryFullness, object>;

export function FullnessCard({
  percent,
  fullness,
  learned,
  yours,
  onShowYours,
}: {
  percent: number;
  fullness: MemoryFullness;
  learned: number;
  yours: number;
  onShowYours: () => void;
}) {
  const locale = useLocale();

  const share = learned + yours === 0 ? 0 : learned / (learned + yours);
  const tone = FULLNESS_TONE[fullness];
  return (
    <EditorCard className="gap-3">
      <div className="flex items-baseline gap-1.5">
        <span className={cn("text-display-2xl font-medium tabular-nums", tone.text)}>
          {percent}%
        </span>
        <span className="text-small-body text-muted-foreground">
          {m.agent_editors_full({}, { locale })}
        </span>
      </div>
      <StackedProgress
        ariaLabel={m.agent_editors_memory_is_percent_full({ percent }, { locale })}
        className="h-2"
        segments={[
          {
            value: Math.round(percent * share),
            tone: tone.learned,
            label: m.agent_editors_learned({}, { locale }),
          },
          {
            value: Math.round(percent * (1 - share)),
            tone: tone.yours,
            label: m.agent_editors_yours({}, { locale }),
          },
        ]}
        total={100}
      />
      <div className="flex gap-3 text-eyebrow text-muted-foreground tabular-nums empty:hidden">
        {learned > 0 ? (
          <span className="flex items-center gap-1.5">
            <StatusDot size="sm" tone={tone.learnedDot} />
            {isSingular(learned, locale)
              ? m.agent_editors_learned_count_one({ count: learned }, { locale })
              : m.agent_editors_learned_count_other({ count: learned }, { locale })}
          </span>
        ) : null}
        {yours > 0 ? (
          <span className="flex items-center gap-1.5">
            <StatusDot size="sm" tone={tone.yours} />
            {isSingular(yours, locale)
              ? m.agent_editors_yours_count_one({ count: yours }, { locale })
              : m.agent_editors_yours_count_other({ count: yours }, { locale })}
          </span>
        ) : null}
      </div>
      <p className="text-small-body text-fg-2">{FULLNESS_COPY(locale)[fullness]}</p>
      {fullness === "full" ? (
        <Button
          className="self-start"
          onClick={onShowYours}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.agent_editors_show_my_notes({}, { locale })}
        </Button>
      ) : null}
    </EditorCard>
  );
}

export function HistoryCard({
  revisions,
  disabled,
  onRestore,
}: {
  /** Newest first. */
  revisions: readonly { id: string; name: string }[];
  /** Going back replaces the file, so edits on screen have to settle first. */
  disabled: boolean;
  onRestore: (id: string) => void;
}) {
  const locale = useLocale();

  return (
    <EditorCard className="gap-4">
      <h2 className="flex items-center gap-2 text-item-title font-medium text-fg">
        <History aria-hidden="true" className="size-3.5 text-muted-foreground" />
        {m.agent_editors_memory_older_versions({}, { locale })}
      </h2>
      <Timeline ariaLabel={m.agent_editors_memory_history({}, { locale })}>
        {revisions.map((revision, index) => (
          <TimelineEvent
            key={revision.id}
            meta={
              index === 0 ? (
                m.agent_editors_current_version({}, { locale })
              ) : (
                <Button
                  aria-label={m.agent_editors_go_back_to_name({ name: revision.name }, { locale })}
                  className="-ml-2"
                  disabled={disabled}
                  onClick={() => onRestore(revision.id)}
                  size="xs"
                  type="button"
                  variant="ghost"
                >
                  {m.agent_editors_go_back_to_this({}, { locale })}
                </Button>
              )
            }
            title={revision.name}
          />
        ))}
      </Timeline>
    </EditorCard>
  );
}
