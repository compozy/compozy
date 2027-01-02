import type { DayCard } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";
import { View } from "react-native";

import {
  fixtureDayCard,
  fixtureDayCards,
  fixtureDayReportsTranscript,
  fixtureQuietDayCard,
} from "@/data/fixture-day-cards";
import { fixtureImageUri } from "@/data/fixture-image";
import {
  fixtureAgentEventsTranscript,
  fixtureCompactionTranscript,
  fixtureLongDiffTranscript,
  fixtureMovedTranscript,
  fixtureReceiptsTranscript,
  fixtureReportTranscript,
  fixtureSessionMessagesTranscript,
  fixtureSteeredTranscript,
  fixtureStoppedTranscript,
  fixtureThinkingTranscript,
} from "@/data/fixture-transcript-events";
import {
  fixtureChangesTranscript,
  fixtureFailedTranscript,
  fixtureImageTranscript,
  fixtureReplayTranscript,
  fixtureToolsTranscript,
  fixtureWorkingTranscript,
} from "@/data/fixture-transcripts";

import { NO_DAY_CARDS, type DayCards } from "./day-cards";
import { JumpToLatest } from "./jump-to-latest";
import { OutgoingMessage } from "./outgoing-message";
import { transcriptRows, type TranscriptRow } from "./transcript-model";
import { TranscriptPart, type TranscriptView } from "./transcript-part";
import { visibleRows } from "./transcript-rows";

const noop = () => undefined;

const ACTIONS = {
  session: { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" },
  loadAttachment: async () => ({ uri: fixtureImageUri }),
  onQuote: noop,
  onFork: noop,
  forkDisabled: false,
  onOpenChanges: noop,
  onOpenTalk: noop,
} satisfies Partial<TranscriptView>;

/** Rows in the language of the gallery. */
type StoryRows = (locale: Locale) => readonly TranscriptRow[];

/** Rows of a transcript, open or closed. A tap changes one row. */
function Rows({ rows: rowsIn, open }: { rows: StoryRows; open: boolean }) {
  const locale = useLocale();
  const rows = rowsIn(locale);
  const [toggled, setToggled] = useState<ReadonlySet<string>>(new Set());
  const isOpen = (key: string) => toggled.has(key) !== open;
  const view: TranscriptView = {
    ...ACTIONS,
    isOpen,
    toggle: key =>
      setToggled(current => {
        const next = new Set(current);
        if (!next.delete(key)) next.add(key);
        return next;
      }),
  };
  const openKeys = new Set(rows.map(row => row.key).filter(isOpen));
  return (
    <View className="gap-2">
      {visibleRows(rows, openKeys).map(row => (
        <TranscriptPart key={row.key} row={row} view={view} />
      ))}
    </View>
  );
}

/** Rows of one kind, also the ones behind the line of a finished turn. */
const only = (rows: readonly TranscriptRow[], kind: TranscriptRow["kind"]) =>
  rows.flatMap(row => (row.kind === "fold" ? row.rows : [row])).filter(row => row.kind === kind);

const tools: StoryRows = locale =>
  transcriptRows(fixtureToolsTranscript, true, locale).flatMap((row): readonly TranscriptRow[] =>
    row.kind === "work" ? row.items : row.kind === "tool" ? [row] : []
  );

const meta = {
  title: "Screens/Transcript parts",
  component: Rows,
  args: { rows: tools, open: false },
} satisfies Meta<typeof Rows>;

export default meta;
type Story = StoryObj<typeof meta>;

export const ToolCallsClosed: Story = {};

export const ToolCallsOpen: Story = { args: { open: true } };

/** Calls that ended join into one line, and the call that runs stays below them. */
export const Working: Story = {
  args: { rows: locale => transcriptRows(fixtureWorkingTranscript, true, locale) },
};

/** One line holds the work of a finished turn. The answer and the changed files stay. */
export const FinishedTurn: Story = {
  args: { rows: locale => transcriptRows(fixtureChangesTranscript, false, locale) },
};

export const FinishedTurnOpen: Story = {
  args: { rows: locale => transcriptRows(fixtureChangesTranscript, false, locale), open: true },
};

export const Thought: Story = {
  args: {
    rows: locale => only(transcriptRows(fixtureReplayTranscript, false, locale), "thought"),
    open: true,
  },
};

/** A long message starts cut, and the agent thinks now. */
export const Thinking: Story = {
  args: { rows: locale => transcriptRows(fixtureThinkingTranscript, true, locale) },
};

export const Plan: Story = {
  args: { rows: locale => only(transcriptRows(fixtureWorkingTranscript, true, locale), "plan") },
};

export const Subagents: Story = {
  args: {
    rows: locale =>
      [fixtureWorkingTranscript, fixtureToolsTranscript, fixtureChangesTranscript].flatMap(
        entries => only(transcriptRows(entries, true, locale), "subagents")
      ),
    open: true,
  },
};

/** The diff starts at 60 lines. A long line scrolls sideways. */
export const LongDiff: Story = {
  args: { rows: locale => transcriptRows(fixtureLongDiffTranscript, true, locale), open: true },
};

export const UserMessages: Story = {
  args: {
    rows: locale =>
      only(
        [
          ...transcriptRows(fixtureReplayTranscript, false, locale),
          ...transcriptRows(fixtureImageTranscript, false, locale),
        ],
        "user"
      ),
  },
};

/** What a long press on a message shows. */
export const UserMessageActions: Story = {
  args: {
    rows: locale => only(transcriptRows(fixtureReplayTranscript, false, locale), "user"),
    open: true,
  },
};

export const Steered: Story = {
  args: { rows: locale => transcriptRows(fixtureSteeredTranscript, false, locale) },
};

export const Stopped: Story = {
  args: { rows: locale => transcriptRows(fixtureStoppedTranscript, false, locale) },
};

export const Failed: Story = {
  args: {
    rows: locale => transcriptRows(fixtureFailedTranscript, false, locale, "Studio MacBook Pro"),
  },
};

/** A tap on "Context compacted" shows its summary. */
export const Compaction: Story = {
  args: { rows: locale => transcriptRows(fixtureCompactionTranscript, false, locale) },
};

export const MovedToAnotherComputer: Story = {
  args: { rows: locale => transcriptRows(fixtureMovedTranscript, false, locale) },
};

/** The message that opened the session, a mark, and messages of an automation and of a monitor. */
export const SessionMessages: Story = {
  args: { rows: locale => transcriptRows(fixtureSessionMessagesTranscript, false, locale) },
};

/** A refused request, an answered question, a warning, and a sign-in that the computer needs. */
export const Receipts: Story = {
  args: {
    rows: locale => transcriptRows(fixtureReceiptsTranscript, false, locale, "Studio MacBook Pro"),
  },
};

export const Report: Story = {
  args: { rows: locale => transcriptRows(fixtureReportTranscript, false, locale) },
};

const withToday = (card: DayCard): DayCards => ({
  cards: new Map([card, ...fixtureDayCards.slice(1)].map(item => [item.anchor_report_id, item])),
  loading: false,
});

const dayRows =
  (cards: DayCards): StoryRows =>
  locale =>
    transcriptRows(fixtureDayReportsTranscript, false, locale, undefined, true, cards);

/** Two days of an always-on agent: one card for each day, and no later report. */
export const AgentDays: Story = { args: { rows: dayRows(withToday(fixtureDayCard)) } };

export const AgentDaysOpen: Story = {
  args: { rows: dayRows(withToday(fixtureDayCard)), open: true },
};

/** One schedule found nothing, and the last check of the other one was incomplete. */
export const AgentDayIncomplete: Story = {
  args: { rows: dayRows(withToday(fixtureQuietDayCard)) },
};

/** The computer did not answer yet. */
export const AgentDaysLoading: Story = {
  args: { rows: dayRows({ ...NO_DAY_CARDS, loading: true }) },
};

/** The computer has no day cards, so each report keeps its own card. */
export const AgentDaysUnavailable: Story = { args: { rows: dayRows(NO_DAY_CARDS) } };

/** What a check-in changed, and what stopped an always-on agent. */
export const AgentEvents: Story = {
  args: { rows: locale => transcriptRows(fixtureAgentEventsTranscript, false, locale) },
};

export const Outgoing: Story = {
  render: () => (
    <View className="gap-6">
      <OutgoingMessage
        prompt={{
          id: "out_1",
          text: "Do it. Start with the table.",
          images: [],
          status: "sending",
        }}
        onRetry={noop}
      />
      <OutgoingMessage
        prompt={{
          id: "out_2",
          text: "What changed at 14:00?",
          images: [fixtureImageUri],
          status: "failed",
        }}
        onRetry={noop}
      />
    </View>
  ),
};

/** Without unread messages, with one, and with more than the count shows. */
export const JumpDown: Story = {
  render: () => (
    <View className="gap-4">
      {[0, 1, 240].map(unread => (
        <View key={unread} className="h-16">
          <JumpToLatest unread={unread} onPress={noop} />
        </View>
      ))}
    </View>
  ),
};
