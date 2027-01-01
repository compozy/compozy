import {
  derivePendingPermissions,
  type PendingInteraction,
  type PermissionRequest,
  type TranscriptEntry,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import { session_status_count_needs_you_one } from "@compozy/i18n/messages/session_status";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";
import { View } from "react-native";

import { fixtureImageUri } from "@/data/fixture-image";
import { createFixtureNeedsYou } from "@/data/fixture-needs-you";
import { fixturePermission, fixtureQuestion, fixtureStudioSessions } from "@/data/fixture-sessions";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import {
  fixtureAgentTalkTranscript,
  fixtureReportTranscript,
} from "@/data/fixture-transcript-events";
import {
  fixtureFailedTranscript,
  fixtureImageTranscript,
  fixtureLongTranscript,
  fixturePermissionTranscript,
  fixtureQuestionTranscript,
  fixtureReplayTranscript,
  fixtureToolsTranscript,
  fixtureWorkingTranscript,
} from "@/data/fixture-transcripts";
import { fixtureSession } from "@/data/fixtures";
import { fixtureRequests, type RequestFixture } from "@/data/needs-you-fixtures";
import type { TranscriptMessage } from "@/data/sessions";
import { NeedsYouStoreProvider } from "@/features/needs-you/needs-you-context";
import { NeedsYouStore } from "@/features/needs-you/needs-you-store";

import type { ComposerProps } from "./composer/composer";
import type { ComposerImage } from "./composer/composer-store";
import type { QueuedPrompt } from "./composer/queued-prompts";
import { sendModeChoices } from "./composer/send-feedback";
import { STORY_COMPOSER, STORY_TURN } from "./composer/story-composer";
import { sessionMenu } from "./list/session-menu";
import { SessionScreen, type SessionScreenProps, type SessionScreenState } from "./session-screen";
import { sessionStatus, staleStatus, type SessionSignal } from "./session-status";
import { SessionTranscript } from "./transcript/session-transcript";
import { transcriptRows, type TranscriptRow } from "./transcript/transcript-model";

const noop = () => undefined;
const COMPUTER = "Studio MacBook Pro";
const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };
const PROJECT = "platform";

/** The words follow the language of the gallery. */
type StorySignal = (locale: Locale) => SessionSignal;
const signalOf =
  (badge: Parameters<typeof sessionStatus>[0]["badge"]): StorySignal =>
  locale =>
    sessionStatus({ badge }, locale);

const WORKING = signalOf("running");
const IDLE = signalOf("idle");
const NEEDS_APPROVAL = signalOf("waiting-for-auth");
const NEEDS_ANSWER = signalOf("waiting-for-input");

const menuSession = fixtureStudioSessions.find(({ id }) => id === REF.sessionId);
const menuOf = (locale: Locale) => ({
  verbs: menuSession ? sessionMenu(menuSession, true, locale) : [],
  onAction: noop,
  onOpenDetails: noop,
  onOpenChanges: noop,
});

const composer: SessionScreenProps["composer"] = STORY_COMPOSER;
const running = { ...composer, ...STORY_TURN };

const queued = (id: string, text: string, imageCount = 0): QueuedPrompt => ({
  id,
  entryId: id,
  text,
  preview: text,
  code: false,
  source: null,
  state: null,
  imageCount,
  actions: ["edit", "steer", "remove"],
});

type Ready = Extract<SessionScreenState, { status: "ready" }> & {
  rows: readonly TranscriptRow[];
};
/** The rows of an open session have text in the language of the gallery. */
type StoryState = (locale: Locale) => Ready;

function ready(
  entries: readonly TranscriptEntry<TranscriptMessage>[],
  change: Partial<Ready> = {}
): StoryState {
  return locale => ({
    status: "ready",
    rows: transcriptRows(entries, change.working ?? false, locale),
    outgoing: [],
    connection: "live",
    loadingOlder: false,
    working: false,
    ...change,
  });
}

const passCheck = async () => true;

interface Waiting {
  interactions: readonly PendingInteraction[];
  permissions: readonly PermissionRequest[];
}

/** The session over an in-memory computer that accepts each answer. */
function WaitingScreen({ waitingOn, ...props }: SessionScreenProps & { waitingOn: Waiting }) {
  const { deviceId } = fixtureSession;
  const [store] = useState(
    () =>
      new NeedsYouStore({ selfDeviceId: deviceId, api: createFixtureNeedsYou([], { deviceId }) })
  );
  return (
    <NeedsYouStoreProvider store={store} confirm={passCheck}>
      <EditableScreen
        {...props}
        asks={{
          session: { ...REF, sessionId: waitingOn.interactions[0]?.session_id ?? REF.sessionId },
          computerName: COMPUTER,
          place: `${PROJECT} · ${COMPUTER}`,
          interactions: waitingOn.interactions,
          permissions: waitingOn.permissions,
          onChanged: noop,
        }}
      />
    </NeedsYouStoreProvider>
  );
}

const permissionsIn = (entries: readonly TranscriptEntry<TranscriptMessage>[]) =>
  derivePendingPermissions(entries.map(({ message }) => ({ content: message.parts })));

/** Requests of the queue fixtures, as if one session had all of them. */
function waitingFixtures(...requests: RequestFixture[]): Waiting {
  return {
    interactions: requests.map(({ interaction }) => ({
      ...interaction,
      session_id: fixturePermission.session_id,
    })),
    permissions: requests.flatMap(({ permission }) => permission ?? []),
  };
}

/** The field accepts text in the gallery, so its growth and the keyboard can be checked. */
function EditableScreen({ composer: initial, ...props }: SessionScreenProps) {
  const [text, setText] = useState(initial.text);
  const editable: Omit<ComposerProps, "bottomInset"> = {
    ...initial,
    text,
    canSend:
      !initial.worktree && (initial.canSend || (text.trim() !== "" && initial.images.length === 0)),
    onChangeText: setText,
  };
  return <SessionScreen {...props} composer={editable} />;
}

interface StoryArgs extends Omit<
  SessionScreenProps,
  "header" | "asks" | "state" | "renderTranscript"
> {
  state: Exclude<SessionScreenState, { status: "ready" }> | StoryState;
  title: string;
  agentName: string | null;
  /** Null before the session loads. */
  signal: StorySignal | null;
  waitingOn?: Waiting;
}

function StoryScreen({ title, agentName, signal, waitingOn, state, ...props }: StoryArgs) {
  const locale = useLocale();
  const shown = typeof state === "function" ? state(locale) : state;
  const screen: SessionScreenProps = {
    ...props,
    state: shown,
    renderTranscript: transcript =>
      shown.status === "ready" ? <SessionTranscript {...transcript} rows={shown.rows} /> : null,
    header: {
      session: REF,
      title,
      agentName,
      status: signal && signal(locale),
      projectName: signal ? PROJECT : null,
      computerName: props.computerName,
      onBack: noop,
      menu: signal ? menuOf(locale) : undefined,
    },
  };
  return (
    <View className="flex-1 bg-background">
      {waitingOn ? (
        <WaitingScreen {...screen} waitingOn={waitingOn} />
      ) : (
        <EditableScreen {...screen} />
      )}
    </View>
  );
}

function MarksScreen(props: StoryArgs) {
  const [source] = useState(() => createFixtureDataSource({ signedIn: true, latencyMs: 0 }));
  return (
    <DataSourceProvider value={source}>
      <StoryScreen {...props} />
    </DataSourceProvider>
  );
}

const meta = {
  title: "Screens/Session",
  args: {
    title: "Partner replay analysis",
    agentName: "claude",
    signal: IDLE,
    state: ready(fixtureReplayTranscript),
    computerName: COMPUTER,
    composer,
    onBack: noop,
    onRetry: noop,
    onRetryPrompt: noop,
    onQuote: noop,
    onFork: noop,
    onOpenChanges: noop,
    onOpenTalk: noop,
    loadAttachment: async () => ({ uri: fixtureImageUri }),
  },
  parameters: { gallery: "screen" },
  render: args => <StoryScreen {...args} />,
} satisfies Meta<StoryArgs>;

export default meta;
type Story = StoryObj<StoryArgs>;

export const Finished: Story = {};

const missing = { name: "partner-replay", onContinue: noop };
export const MissingWorktree: Story = { args: { composer: { ...composer, worktree: missing } } };
export const WorktreeNotSent: Story = {
  args: {
    state: ready(fixtureReplayTranscript, {
      outgoing: [
        {
          id: "out_1",
          text: "Start with the table.",
          images: [],
          status: "failed",
          missingWorktreeId: "wt_1",
          awaitingRepair: true,
        },
      ],
    }),
    composer: { ...composer, worktree: missing },
  },
};
export const RepairingWorktree: Story = {
  args: { composer: { ...composer, worktree: { ...missing, pending: true } } },
};
export const WorktreeChanged: Story = {
  args: { composer: { ...composer, worktree: { ...missing, failure: "changed" } } },
};
export const WorktreeBusy: Story = {
  args: { composer: { ...composer, worktree: { ...missing, failure: "busy" } } },
};
export const WorktreeOffline: Story = {
  args: { composer: { ...composer, worktree: { ...missing, failure: "offline" } } },
};
export const WorktreeRepairFailed: Story = {
  args: { composer: { ...composer, worktree: { ...missing, failure: "failed" } } },
};
export const OlderComputer: Story = {
  args: { composer: { ...composer, worktree: { onContinue: noop, failure: "computer" } } },
};

/** A plan, a command that still runs, and "Stop" in the composer. */
export const Working: Story = {
  args: {
    signal: WORKING,
    state: ready(fixtureWorkingTranscript, { working: true }),
    composer: running,
  },
};

export const Stopping: Story = {
  args: {
    signal: WORKING,
    state: ready(fixtureWorkingTranscript, { working: true }),
    composer: {
      ...running,
      stopping: true,
      canSteer: false,
      sendChoices: sendModeChoices({ stopping: true, queueFull: false }),
    },
  },
};

/** Tap a call to open it. The first one offers "Show full output". */
export const ToolCalls: Story = {
  args: {
    title: "Move the checkout form to server actions",
    agentName: "cursor",
    signal: WORKING,
    state: ready(fixtureToolsTranscript, { working: true }),
    composer: { ...running, runtime: { provider: "cursor", model: "composer-3" } },
  },
};

/** Scroll up to see "Jump to latest". */
export const LongTranscript: Story = {
  args: { title: "Settlement retry investigation", state: ready(fixtureLongTranscript) },
};

export const LoadingOlder: Story = {
  args: { state: ready(fixtureReplayTranscript, { loadingOlder: true }) },
};

/** The line above the first message opens the source. */
export const Forked: Story = {
  args: {
    title: "Partner replay analysis, second try",
    origin: { text: "Forked from Partner replay analysis", onOpen: noop },
  },
};

/** An always-on session shows its agent, and not the title of the session. */
export const AlwaysOnAgent: Story = {
  args: {
    title: "Merge Gate",
    agentName: "merge-gate",
    signal: locale => ({
      glyph: "attention",
      tone: "warning",
      needsYou: true,
      label: session_status_count_needs_you_one({ count: 1 }, { locale }),
    }),
    state: ready(fixtureReportTranscript),
  },
};

/** The messages between agents stay behind marks. A mark takes the names from the computer. */
export const AgentMarks: Story = {
  args: { state: ready(fixtureAgentTalkTranscript) },
  render: args => <MarksScreen {...args} />,
};

export const NewSession: Story = {
  args: {
    title: "New session",
    state: ready([]),
    composer: { ...composer, commands: [], contextPercent: null, autoFocus: true },
  },
};

export const ProviderSignedOut: Story = {
  args: {
    title: "New session",
    state: ready([], {
      outgoing: [{ id: "out_1", text: "Review the report.", images: [], status: "failed" }],
    }),
    composer: {
      ...composer,
      commands: [],
      contextPercent: null,
      computerName: COMPUTER,
      feedback: {
        kind: "refused",
        lead: "not_sent",
        rest: { text: "Claude is signed out." },
        needsLogin: true,
      },
    },
  },
};

export const TurnFailed: Story = {
  args: {
    title: "Rollback drill for the 25% canary",
    signal: signalOf("failed"),
    state: ready(fixtureFailedTranscript),
  },
};

/** The request takes the place of the composer. Its outcome stays for 8 seconds. */
export const PermissionPending: Story = {
  args: {
    title: "Ship the Mexico partial-refund fix",
    signal: NEEDS_APPROVAL,
    state: ready(fixturePermissionTranscript),
    composer: running,
    waitingOn: {
      interactions: [fixturePermission],
      permissions: permissionsIn(fixturePermissionTranscript),
    },
  },
};

export const QuestionPending: Story = {
  args: {
    title: "Cut settlement reads over to ledger v2",
    agentName: "codex",
    signal: NEEDS_ANSWER,
    state: ready(fixtureQuestionTranscript),
    composer: running,
    waitingOn: { interactions: [fixtureQuestion], permissions: [] },
  },
};

/** "1/3": the next request comes after the answer to this one. */
export const SeveralRequestsPending: Story = {
  args: {
    title: "Ship the Mexico partial-refund fix",
    signal: NEEDS_APPROVAL,
    state: ready(fixturePermissionTranscript),
    composer: running,
    waitingOn: waitingFixtures(
      fixtureRequests.fileChange,
      fixtureRequests.longCommand,
      fixtureRequests.choices
    ),
  },
};

export const IrreversibleCommandPending: Story = {
  args: {
    title: "Prepare the 2026.12 release",
    signal: NEEDS_APPROVAL,
    state: ready(fixturePermissionTranscript),
    composer: running,
    waitingOn: waitingFixtures(fixtureRequests.irreversible),
  },
};

/** The title and the place end early. The state and the menu stay. */
export const LongTitle: Story = {
  args: {
    title: "Product images load slowly on the category page and shift the layout on small phones",
    signal: WORKING,
    state: ready(fixtureWorkingTranscript, { working: true }),
    composer: running,
  },
};

export const ImageInTranscript: Story = {
  args: { title: "Error rate at 14:00", state: ready(fixtureImageTranscript) },
};

export const PromptSending: Story = {
  args: {
    state: ready(fixtureReplayTranscript, {
      outgoing: [
        { id: "out_1", text: "Do it. Start with the table.", images: [], status: "sending" },
      ],
    }),
  },
};

/** The messages wait above the field, not in the transcript. */
export const PromptQueued: Story = {
  args: {
    signal: WORKING,
    state: ready(fixtureWorkingTranscript, { working: true }),
    composer: {
      ...running,
      queued: [
        queued("queued_1", "Then write the alert for events that wait more than 24 hours."),
        queued("queued_2", "Use this chart.", 1),
      ],
    },
  },
};

export const PromptNotSent: Story = {
  args: {
    state: ready(fixtureReplayTranscript, {
      connection: "reconnecting",
      outgoing: [
        { id: "out_1", text: "Do it. Start with the table.", images: [], status: "failed" },
      ],
    }),
  },
};

/** The header says what the session list says, and not the last known state of the session. */
export const ComputerOffline: Story = {
  args: {
    signal: () => staleStatus("Offline · last seen 42 min ago"),
    state: ready(fixtureReplayTranscript, { connection: "reconnecting" }),
    composer: { ...composer, onOpenRuntime: undefined },
  },
};

export const Reconnecting: Story = {
  args: {
    signal: WORKING,
    state: ready(fixtureWorkingTranscript, { connection: "reconnecting", working: true }),
    composer: running,
  },
};

const image = (id: string, status: ComposerImage["status"]): ComposerImage => ({
  id,
  uri: fixtureImageUri,
  status,
});

/** An image without text is enough to send. */
export const ImageReady: Story = {
  args: { composer: { ...composer, images: [image("img_1", "ready")], canSend: true } },
};

export const ImagesUploading: Story = {
  args: {
    composer: {
      ...composer,
      text: "What changed at 14:00?",
      images: [
        image("img_1", "ready"),
        image("img_2", "uploading"),
        image("img_3", "preparing"),
        image("img_4", "preparing"),
      ],
    },
  },
};

export const ImageUploadFailed: Story = {
  args: {
    composer: {
      ...composer,
      text: "What changed at 14:00?",
      images: [image("img_1", "failed")],
      notice: "upload_failed",
    },
  },
};

export const ImageTooLarge: Story = {
  args: { composer: { ...composer, notice: "too_large" } },
};

export const ImageRefused: Story = {
  args: { composer: { ...composer, notice: "refused_type" } },
};

export const CameraDenied: Story = {
  args: { composer: { ...composer, notice: "camera_denied" } },
};

export const LongPrompt: Story = {
  args: {
    composer: {
      ...composer,
      text: "Write a short report for the partners team.\n\nInclude:\n- the three partners\n- the number of lost events\n- the date of the correction\n- the next step for each partner\n\nKeep it under one page.",
      canSend: true,
    },
  },
};

export const Loading: Story = { args: { signal: null, state: { status: "loading" } } };

export const ComputerDoesNotAnswer: Story = {
  args: { signal: null, state: { status: "unreachable" } },
};

export const Moved: Story = {
  args: { signal: null, state: { status: "moved", computerName: "Home iMac" } },
};

export const NoLongerExists: Story = {
  args: { signal: null, state: { status: "gone" } },
};
