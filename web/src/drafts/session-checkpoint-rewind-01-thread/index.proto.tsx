import { useEffect, useState, type ReactNode } from "react";

import { toast } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { PermissionDockView } from "@/systems/session/components/permission-dock-view";

import { goToState } from "../always-on-agents-shared/go-to-state";
import {
  RewindSessionWindow,
  type RewindComposerConfig,
} from "../session-checkpoint-rewind-shared/rewind-window";
import {
  CHECKPOINTS_PAGE_1,
  CHECKPOINTS_PAGE_2,
  CHECKPOINTS_TOTAL_VOLUME,
  DISCARDED_PROMPT_TEXT,
  PREVIEW_FILES_AND_CONVERSATION,
  PREVIEW_HEAD_MOVED_LARGE,
  PREVIEW_HIDDEN_CONFLICT,
  PREVIEW_QUEUED_BLOCKED,
  PREVIEW_SHARED_WORKSPACE,
  PREVIEW_STOP_AND_REWIND,
  REWIND_OPEN_PERMISSION,
  REWIND_OPEN_PERMISSION_DETAIL,
  REWIND_PLAN_CHANGED_ERROR,
  REWIND_PROJECT,
  REWIND_QUEUED_MESSAGES,
  REWIND_TURNS_AFTER_CUT,
  REWIND_TURNS_IDLE,
  REWIND_TURNS_STREAMING,
  rewindSessionRow,
  rewindSidebarSessions,
  type RewindThreadTurn,
} from "../session-checkpoint-rewind-shared/rewind-fixtures";
import {
  RewindEditModeComposer,
  RewindSlashComposer,
} from "../session-checkpoint-rewind-shared/rewind-composer-slash-menu";
import {
  RewindQueuePreviewStrip,
  RewindThread,
} from "../session-checkpoint-rewind-shared/rewind-thread";
import type {
  RewindMode,
  SessionCheckpointItem,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../session-checkpoint-rewind-shared/rewind-types";
import { SessionCheckpointPickerDialogView } from "../session-checkpoint-rewind-shared/session-checkpoint-picker-dialog-view";
import { SessionRewindDialogView } from "../session-checkpoint-rewind-shared/session-rewind-dialog-view";

export const meta = definePrototype({
  title: "Session checkpoint rewind",
  spec: "session-checkpoint-rewind",
  surface: "S1 S2 S3 S4",
  route: "/sessions/:sessionId",
  roles: ["operator", "viewer"],
  states: [
    { id: "populated-idle", label: "Thread · Idle with rewind actions" },
    { id: "streaming-active", label: "Thread · Streaming turn & open approval" },
    { id: "confirm-files-and-conversation", label: "Confirm · Conversation and files" },
    { id: "confirm-stop-and-rewind", label: "Confirm · Stop and rewind (active turn)" },
    { id: "confirm-shared-workspace", label: "Confirm · Shared checkout (named conflict)" },
    { id: "confirm-hidden-conflict", label: "Confirm · Shared checkout (hidden conflict)" },
    { id: "confirm-head-moved-large", label: "Confirm · Commits since checkpoint & 218 files" },
    { id: "confirm-queued-blocked", label: "Confirm · Queued messages blocking rewind" },
    { id: "confirm-loading", label: "Confirm · Loading preview" },
    { id: "confirm-error-recovery", label: "Confirm · Files changed since preview" },
    { id: "rewound-toast", label: "Thread · Rewound with confirmation toast" },
    { id: "picker-rewind", label: "Picker · Browse and search checkpoints (/rewind)" },
    { id: "picker-empty", label: "Picker · Empty session (no checkpoints yet)" },
    { id: "composer-slash-rewind", label: "Composer · /rewind slash command menu" },
  ],
});

interface ConfirmScene {
  preview: SessionRewindPreview | null;
  loading?: boolean;
  defaultMode: RewindMode;
  error?: SessionRewindErrorState | null;
  streaming?: boolean;
  queued?: boolean;
  sharedConflict?: boolean;
}

const CONFIRM_SCENES: Record<string, ConfirmScene> = {
  "confirm-files-and-conversation": {
    preview: PREVIEW_FILES_AND_CONVERSATION,
    defaultMode: "files",
  },
  "confirm-stop-and-rewind": {
    preview: PREVIEW_STOP_AND_REWIND,
    defaultMode: "files",
    streaming: true,
  },
  "confirm-shared-workspace": {
    preview: PREVIEW_SHARED_WORKSPACE,
    defaultMode: "conversation",
    sharedConflict: true,
  },
  "confirm-hidden-conflict": {
    preview: PREVIEW_HIDDEN_CONFLICT,
    defaultMode: "conversation",
  },
  "confirm-head-moved-large": {
    preview: PREVIEW_HEAD_MOVED_LARGE,
    defaultMode: "files",
  },
  "confirm-queued-blocked": {
    preview: PREVIEW_QUEUED_BLOCKED,
    defaultMode: "files",
    streaming: true,
    queued: true,
  },
  "confirm-loading": {
    preview: null,
    loading: true,
    defaultMode: "files",
  },
  "confirm-error-recovery": {
    preview: PREVIEW_FILES_AND_CONVERSATION,
    defaultMode: "files",
    error: REWIND_PLAN_CHANGED_ERROR,
  },
};

const RECEIPT_TOAST_ID = "session-checkpoint-rewind-receipt";

function ConfirmOverlay({ scene }: { scene: ConfirmScene }) {
  const [mode, setMode] = useState<RewindMode>(scene.defaultMode);
  const [allFilesLoaded, setAllFilesLoaded] = useState(false);
  const [error, setError] = useState<SessionRewindErrorState | null>(scene.error ?? null);

  return (
    <SessionRewindDialogView
      allFilesLoaded={allFilesLoaded}
      error={error}
      loading={scene.loading}
      mode={mode}
      onConfirm={() => goToState("rewound-toast")}
      onLoadRemainingFiles={() => setAllFilesLoaded(true)}
      onModeChange={nextMode => {
        setMode(nextMode);
        if (nextMode === "conversation") setError(null);
      }}
      onOpenChange={open => {
        if (!open) goToState(scene.streaming ? "streaming-active" : "populated-idle");
      }}
      onRefreshPreview={() => goToState("confirm-files-and-conversation")}
      onSwitchToConversationOnly={() => {
        setMode("conversation");
        setError(null);
      }}
      open
      preview={scene.preview}
      targetAttachmentCount={scene.preview?.targetAttachmentCount ?? 0}
      targetCheckpointIndex={scene.preview?.targetCheckpointIndex ?? 3}
      targetCreatedAtLabel={scene.preview?.targetCreatedAtLabel ?? "3m ago"}
      targetPromptPreview={scene.preview?.targetPromptPreview ?? DISCARDED_PROMPT_TEXT}
    />
  );
}

function PickerOverlay({ empty }: { empty: boolean }) {
  const [query, setQuery] = useState("");
  const [loadedOlder, setLoadedOlder] = useState(false);

  const allLoaded: readonly SessionCheckpointItem[] = empty
    ? []
    : loadedOlder
      ? [...CHECKPOINTS_PAGE_1, ...CHECKPOINTS_PAGE_2]
      : CHECKPOINTS_PAGE_1;

  const normalized = query.trim().toLowerCase();
  const visible =
    normalized.length === 0
      ? allLoaded
      : allLoaded.filter(item => {
          const text =
            item.promptPreview.length > 0
              ? item.promptPreview.toLowerCase()
              : `[${item.attachmentCount} attachment]`;
          return text.includes(normalized) || `#${item.checkpointIndex}`.includes(normalized);
        });

  const hasMore = !empty && !loadedOlder && normalized.length === 0;
  const remainingCount = CHECKPOINTS_TOTAL_VOLUME - allLoaded.length;

  return (
    <SessionCheckpointPickerDialogView
      checkpoints={visible}
      hasMore={hasMore}
      onLoadMore={() => setLoadedOlder(true)}
      onOpenChange={open => {
        if (!open) goToState("populated-idle");
      }}
      onQueryChange={setQuery}
      onSelect={() => goToState("confirm-files-and-conversation")}
      open
      query={query}
      remainingCount={remainingCount}
      totalCount={empty ? 0 : CHECKPOINTS_TOTAL_VOLUME}
    />
  );
}

function RewoundReceiptEffect({ active }: { active: boolean }) {
  useEffect(() => {
    if (!active) return;
    toast.success("Rewound 2 turns and restored 4 files", {
      id: RECEIPT_TOAST_ID,
      duration: Number.POSITIVE_INFINITY,
      action: {
        label: "Copy discarded prompt",
        onClick: () => {
          void navigator.clipboard?.writeText(DISCARDED_PROMPT_TEXT);
          toast.message("Discarded prompt copied", { duration: 2500 });
        },
      },
    });
    return () => {
      toast.dismiss(RECEIPT_TOAST_ID);
    };
  }, [active]);

  return null;
}

function turnsForState(state: string, streaming: boolean): readonly RewindThreadTurn[] {
  if (state === "picker-empty") return [];
  if (state === "rewound-toast") return REWIND_TURNS_AFTER_CUT;
  if (streaming) return REWIND_TURNS_STREAMING;
  return REWIND_TURNS_IDLE;
}

function resolveActiveSessionState(
  isStreaming: boolean,
  isQueued: boolean,
  isEmpty: boolean
): "running" | "attention" | "idle" | "done" {
  if (isStreaming) return isQueued ? "running" : "attention";
  return isEmpty ? "idle" : "done";
}

function renderPrototypeOverlay(state: string, confirmScene: ConfirmScene | undefined): ReactNode {
  if (confirmScene) return <ConfirmOverlay key={state} scene={confirmScene} />;
  if (state === "picker-rewind") return <PickerOverlay empty={false} key={state} />;
  if (state === "picker-empty") return <PickerOverlay empty key={state} />;
  return null;
}

function resolvePrototypeComposer({
  state,
  readOnly,
  isStreaming,
  isQueued,
  editingTurn,
  onClearEditing,
}: {
  state: string;
  readOnly: boolean;
  isStreaming: boolean;
  isQueued: boolean;
  editingTurn: Extract<RewindThreadTurn, { role: "user" }> | null;
  onClearEditing: () => void;
}): RewindComposerConfig {
  if (state === "composer-slash-rewind" && !readOnly) {
    return {
      replace: (
        <RewindSlashComposer
          onDismiss={() => goToState("populated-idle")}
          onSelectRewind={() => goToState("picker-rewind")}
        />
      ),
    };
  }
  if (editingTurn && state === "populated-idle" && !readOnly) {
    return {
      replace: (
        <RewindEditModeComposer
          editingText={editingTurn.text}
          onCancelEdit={onClearEditing}
          onSubmitEdit={onClearEditing}
        />
      ),
    };
  }
  if (isQueued) {
    return {
      above: <RewindQueuePreviewStrip items={REWIND_QUEUED_MESSAGES} />,
      placeholder: "Send a message — type / for commands, @ to mention",
      isRunning: true,
    };
  }
  if (state === "streaming-active") {
    return {
      above: (
        <PermissionDockView
          agentName="Claude"
          countLabel={null}
          decide={() => undefined}
          decisionOptions={["allow-once", "allow-always", "reject-once"]}
          isSubmitting={false}
          permission={REWIND_OPEN_PERMISSION}
          subject={null}
          terminalDetail={REWIND_OPEN_PERMISSION_DETAIL}
        />
      ),
      placeholder: "Queue a follow-up or type /rewind…",
      isRunning: true,
    };
  }
  return {
    placeholder: readOnly
      ? "Read-only session"
      : "Send a message — type / for commands, @ to mention",
    disabled: readOnly,
    isRunning: isStreaming,
  };
}

export default function SessionCheckpointRewindPrototype({ state, role }: PrototypeProps) {
  const [editingTurn, setEditingTurn] = useState<Extract<
    RewindThreadTurn,
    { role: "user" }
  > | null>(null);

  const readOnly = role === "viewer";
  const confirmScene = CONFIRM_SCENES[state];
  const isStreaming = state === "streaming-active" || confirmScene?.streaming === true;
  const isQueued = confirmScene?.queued === true;
  const isEmpty = state === "picker-empty";

  const activeSession = rewindSessionRow(resolveActiveSessionState(isStreaming, isQueued, isEmpty));
  const sidebarSessions = rewindSidebarSessions(activeSession, {
    sharedConflict: confirmScene?.sharedConflict,
  });

  const overlay = renderPrototypeOverlay(state, confirmScene);
  const composer = resolvePrototypeComposer({
    state,
    readOnly,
    isStreaming,
    isQueued,
    editingTurn,
    onClearEditing: () => setEditingTurn(null),
  });

  return (
    <>
      <RewoundReceiptEffect active={state === "rewound-toast"} />
      <RewindSessionWindow
        activeSession={activeSession}
        composer={composer}
        key={state}
        overlay={overlay}
        scope={REWIND_PROJECT}
        sessions={sidebarSessions}
        transcript={
          <RewindThread
            busyForEdit={isStreaming || isQueued}
            busyForRewind={isQueued}
            onEditMessage={turn => setEditingTurn(turn)}
            onRewindToHere={() =>
              goToState(isStreaming ? "confirm-stop-and-rewind" : "confirm-files-and-conversation")
            }
            pinToBottom
            readOnly={readOnly}
            turns={turnsForState(state, isStreaming)}
            workingLabel={isStreaming ? "Claude" : null}
          />
        }
      />
    </>
  );
}
