import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState, type ReactNode } from "react";
import { View } from "react-native";

import { Button } from "@/components/ui";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import { fixtureHomeSessions, fixtureLabels, fixtureStudioSessions } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import { ComputerApiError } from "@/data/api-error";
import type { SessionSummary } from "@/data/sessions";
import { SheetFrame } from "@/gallery/screen-frames";

import { actionFailureReason } from "./session-action-failure";
import { SessionActionsSheet } from "./session-actions-sheet";
import { toggledLabels } from "./session-labels-model";
import { SessionLabelsSheet, type SessionLabelsSheetProps } from "./session-labels-sheet";
import { SessionLaterSheet } from "./session-later-sheet";
import { SessionNoticeBar } from "./session-notice-bar";
import { SessionRenameSheet } from "./session-rename-sheet";
import { confirmForkRepair } from "./use-fork-session";
import { listedSessions } from "./session-threads";

const noop = () => undefined;

const NAME = "Ship the Mexico partial-refund fix";
const LONG_NAME =
  "Compare the settlement totals of every Mexico partner with the archive and explain each gap";
const NO_ANSWER = new ComputerApiError({ status: 0 });
const STALE_LABELS = new ComputerApiError({ status: 409, code: "session_label_stale" });

const COMPUTERS = [
  {
    computer: fixtureComputersByStatus.online,
    sessions: fixtureStudioSessions,
    live: true,
    nextCursor: null,
  },
  {
    computer: fixtureComputersByStatus.offline,
    sessions: fixtureHomeSessions,
    live: false,
    nextCursor: null,
  },
];

/** The long press menu of one fixture session, with a change to it. */
function FixtureActions({ id, change }: { id: string; change?: Partial<SessionSummary> }) {
  const { rows } = listedSessions(COMPUTERS, FIXTURE_NOW, useLocale());
  const row = rows.find(({ session }) => session.id === id);
  if (!row) throw new Error(`The fixtures have no session ${id}.`);
  return (
    <SessionActionsSheet
      row={{ ...row, session: { ...row.session, ...change } }}
      now={FIXTURE_NOW}
      onAction={noop}
    />
  );
}

function RenameFailedSheet() {
  const error = actionFailureReason(NO_ANSWER, useLocale());
  return <SessionRenameSheet name={NAME} error={error} onRename={noop} />;
}

function LaterFailedSheet() {
  const error = actionFailureReason(NO_ANSWER, useLocale());
  return <SessionLaterSheet title={LONG_NAME} now={FIXTURE_NOW} error={error} onConfirm={noop} />;
}

/** Each tap changes the labels in the gallery. */
function EditableLabels({
  assigned: first,
  ...props
}: Omit<SessionLabelsSheetProps, "title" | "state" | "onToggle" | "onRetry"> & {
  assigned: readonly string[];
}) {
  const [assigned, setAssigned] = useState<ReadonlySet<string>>(new Set(first));
  return (
    <SessionLabelsSheet
      {...props}
      title={NAME}
      state={{ status: "ready", catalog: fixtureLabelCatalog, assigned }}
      onToggle={label => setAssigned(toggledLabels(fixtureLabelCatalog, assigned, label))}
      onRetry={noop}
    />
  );
}

const labels = (state: SessionLabelsSheetProps["state"]) => (
  <SessionLabelsSheet title={NAME} state={state} onToggle={noop} onRetry={noop} />
);

const assigned = [fixtureLabels.urgent.id, fixtureLabels.payments.id];

const meta = {
  title: "Screens/Session sheets",
  component: SheetFrame,
  parameters: { gallery: "screen" },
} satisfies Meta<typeof SheetFrame>;

export default meta;
type Story = StoryObj<typeof meta>;

const sheet = (children: ReactNode): Story => ({ args: { children } });

/** Long press on a session that waits for an approval. */
export const Actions = sheet(<FixtureActions id="ses_refund_migration" />);
export const FamilyAttention = sheet(
  <FixtureActions
    id="ses_refund_migration"
    change={{
      attention_acknowledgeable: true,
      children: { total: 2, needs_you: 1, waiting: 1, working: 0, in_review: 0, done: 0 },
    }}
  />
);

/** A stopped session has no "Stop". */
export const ActionsOfStoppedSession = sheet(<FixtureActions id="ses_retry" />);

export const ActionsOfPinnedSession = sheet(
  <FixtureActions id="ses_checkout" change={{ pinned_at: minutesAgo(60) }} />
);

/** A child has no labels of its own. */
export const ActionsOfChild = sheet(<FixtureActions id="ses_replay_early" />);

/** The computer does not answer, so only the verbs of the phone stay. */
export const ActionsOffline = sheet(<FixtureActions id="ses_backup" />);

export const ActionsLongText = sheet(
  <FixtureActions
    id="ses_images"
    change={{
      name: LONG_NAME,
      agent_name: "regional-settlement-investigator",
      workspace_name: "partner-settlement-reconciliation-service",
      branch: "maya/settlement/compare-the-totals-of-every-partner-with-the-archive",
      session_labels: Object.values(fixtureLabels),
    }}
  />
);

export const Rename = sheet(<SessionRenameSheet name={NAME} onRename={noop} />);

export const RenameTooLong = sheet(<SessionRenameSheet name={LONG_NAME} onRename={noop} />);

export const RenameSaving = sheet(<SessionRenameSheet name={NAME} busy onRename={noop} />);

export const RenameFailed = sheet(<RenameFailedSheet />);

export const Later = sheet(<SessionLaterSheet title={NAME} now={FIXTURE_NOW} onConfirm={noop} />);

/** The picker of the system sets the date and the time. */
export const LaterOnDate = sheet(
  <SessionLaterSheet title={NAME} now={FIXTURE_NOW} initialChoice="date" onConfirm={noop} />
);

export const LaterSaving = sheet(
  <SessionLaterSheet
    title={NAME}
    now={FIXTURE_NOW}
    initialChoice="tomorrow"
    busy
    onConfirm={noop}
  />
);

export const LaterFailed = sheet(<LaterFailedSheet />);

export const Labels = sheet(<EditableLabels assigned={assigned} />);

export const LabelsSaving = sheet(<EditableLabels assigned={assigned} busy />);

export const LabelsChangeFailed = sheet(
  <EditableLabels assigned={assigned} failure={{ cause: STALE_LABELS }} />
);

export const LabelsLoading = sheet(labels({ status: "loading" }));

export const LabelsLoadFailed = sheet(labels({ status: "error", cause: NO_ANSWER }));

export const NoLabels = sheet(
  labels({
    status: "ready",
    catalog: { revision: "labels-0", groups: [], labels: [] },
    assigned: new Set(),
  })
);

/** The bars that follow an archive and a fork. */
export const Notices: Story = {
  args: { children: null },
  render: () => (
    <View className="flex-1 items-center justify-end gap-4 bg-background px-4 pb-24">
      <SessionNoticeBar
        notice={{ kind: "seen", marked: 4, acknowledged: 2, skipped: 0, failed: false }}
      />
      <SessionNoticeBar notice={{ kind: "forking", busy: true }} />
      <SessionNoticeBar notice={{ kind: "changingFolder", busy: true }} />
      <SessionNoticeBar notice={{ kind: "archived", count: 1, onUndo: noop }} />
      <SessionNoticeBar notice={{ kind: "archived", count: 2, onUndo: noop }} />
      <SessionNoticeBar notice={{ kind: "started", onOpen: noop }} />
    </View>
  ),
};

/** Opens the same native confirmation as the fork action. */
export const ForkMissingWorktree = sheet(
  <Button label="Fork" onPress={() => void confirmForkRepair("partner-replay")} />
);
