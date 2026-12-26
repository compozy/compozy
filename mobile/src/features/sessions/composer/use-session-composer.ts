import type { PromptSendMode } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import * as Crypto from "expo-crypto";
import { useFocusEffect, useRouter } from "expo-router";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { Alert } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import { sessionRuntimeProjection } from "@/data/session-runtime";
import type { SessionRef } from "@/data/sessions";

import type { OpenSessionView } from "../open-session-view";
import type { SessionStore } from "../session-store";
import type { ComposerProps, ImageSource } from "./composer";
import { MAX_IMAGES } from "./composer-notice";
import { canSendDraft, ComposerStore } from "./composer-store";
import { createDraftStorage } from "./draft-storage";
import { takeInterruptedPick, withPickMark } from "./interrupted-pick";
import { pickFromLibrary, picksBeforeRestart, takePhoto } from "./pick-image";
import { discardImage, prepareImage } from "./prepare-image";
import { isQueueFull, type QueueAction, type QueuedPrompt } from "./queued-prompts";
import { sendModeChoices } from "./send-feedback";
import { commandToken } from "./slash-commands";

export interface SessionComposerInput {
  session: SessionRef;
  store: SessionStore;
  view: OpenSessionView;
  computerName: string;
}

export interface SessionComposer {
  props: Omit<ComposerProps, "bottomInset">;
  /** Puts a part of the transcript with the next message. */
  onQuote(text: string): void;
}

function composerAccess({ summary, stream }: OpenSessionView) {
  // A stopped session has no stream. Queue actions otherwise need a live connection.
  const reachable = summary?.state === "stopped" || stream.connection === "live";
  // The runtime sheet reads the computer directly, even before the first transcript event.
  const runtime = summary?.runtime;
  const beforeFirstTurn =
    stream.connection === "connecting" &&
    runtime?.status === "unbound" &&
    !runtime.generation &&
    !runtime.acp_session_id;
  return { reachable, canOpenRuntime: Boolean(summary) && (reachable || beforeFirstTurn) };
}

/**
 * The composer of one open session. The draft lives here and not in the component, so it stays
 * while a permission or a question takes the place of the composer.
 */
export function useSessionComposer({
  session,
  store,
  view,
  computerName,
}: SessionComposerInput): SessionComposer {
  const locale = useLocale();
  const { sessions, storage } = useDataSource();
  const router = useRouter();
  const [composer] = useState(
    () =>
      new ComposerStore({
        prepare: prepareImage,
        upload: image => sessions.uploadImage(session, image),
        discard: discardImage,
        createId: () => Crypto.randomUUID(),
        drafts: createDraftStorage(storage, session),
      })
  );
  const draft = useSyncExternalStore(composer.subscribe, composer.getSnapshot);
  const { summary, queued, stopping, feedback, contextPercent } = view;
  const turnRunning = summary?.turn_running ?? false;
  const runtime = sessionRuntimeProjection(summary?.runtime);
  const { reachable, canOpenRuntime } = composerAccess(view);

  useEffect(() => {
    store.outbox.takeRefused().forEach(composer.rejoin);
    return composer.dispose;
  }, [composer, store]);
  useEffect(() => {
    if (!takeInterruptedPick(storage, session)) return;
    picksBeforeRestart().then(composer.addImages, () => composer.setNotice("unreadable"));
  }, [composer, session, storage]);
  // The runtime sheet closes over this screen with another selection.
  useFocusEffect(store.refresh);

  const attach = useCallback(
    async (source: ImageSource) => {
      composer.setNotice(null);
      const room = MAX_IMAGES - composer.getSnapshot().images.length;
      try {
        const result = await withPickMark(storage, session, () =>
          source === "camera" ? takePhoto() : pickFromLibrary(Math.max(1, room))
        );
        if (result.kind === "camera_denied") composer.setNotice("camera_denied");
        if (result.kind === "picked") composer.addImages(result.images);
      } catch {
        composer.setNotice("unreadable");
      }
    },
    [composer, session, storage]
  );

  const saveEdit = useCallback(
    async (entryId: string, text: string) => {
      composer.setSaving(true);
      const outcome = await store.queueActions.replace(entryId, text);
      composer.setSaving(false);
      // The user can start another edit during the save.
      if (composer.getSnapshot().editing?.entryId !== entryId) return;
      if (outcome === "saved") composer.endEdit();
      if (outcome === "gone") composer.releaseEdit();
    },
    [composer, store]
  );

  const send = useCallback(
    (choice?: PromptSendMode) => {
      const { editing, text } = composer.getSnapshot();
      if (editing) {
        if (!editing.saving) void saveEdit(editing.entryId, text.trim());
        return;
      }
      const taken = composer.take();
      if (!taken) return;
      // The end of a turn that stops cannot take guidance, so the message waits for it.
      const mode = choice ?? (store.getSnapshot().stopping ? "queue" : undefined);
      store.send(taken, { mode, takeBack: composer.restore });
    },
    [composer, saveEdit, store]
  );

  const queueAction = useCallback(
    (action: QueueAction, { entryId, text }: QueuedPrompt) => {
      if (entryId === null) return;
      if (action === "edit") composer.startEdit(entryId, text);
      if (action === "steer") {
        const turnId = store.getSnapshot().summary?.activity?.turn_id;
        void store.queueActions.steer(entryId, text, turnId || undefined);
      }
      if (action === "remove") {
        if (composer.getSnapshot().editing?.entryId === entryId) composer.endEdit();
        void store.queueActions.remove(entryId);
      }
    },
    [composer, store]
  );

  const stop = useCallback(() => {
    Alert.alert(
      m.mobile_composer_stop_title({}, { locale }),
      m.mobile_composer_stop_body({}, { locale }),
      [
        { text: m.mobile_composer_cancel({}, { locale }), style: "cancel" },
        {
          text: m.mobile_composer_stop({}, { locale }),
          style: "destructive",
          onPress: async () => {
            if (!(await store.cancelTurn())) {
              composer.setNotice({ kind: "stop_failed", computerName });
            }
          },
        },
      ]
    );
  }, [composer, computerName, locale, store]);

  const openRuntime = () =>
    router.push({
      pathname: "/session-runtime",
      params: {
        computer: session.computerId,
        workspace: session.workspaceId,
        session: session.sessionId,
      },
    });

  return {
    onQuote: composer.setQuote,
    props: {
      computerName,
      text: draft.text,
      quote: draft.quote,
      images: draft.images,
      notice: draft.notice,
      feedback,
      queued: reachable ? queued : queued.map(prompt => ({ ...prompt, actions: [] })),
      canSend: canSendDraft(draft),
      turnRunning,
      stopping,
      workingSince: turnRunning ? (summary?.activity?.turn_started_at ?? null) : null,
      canSteer: turnRunning && !stopping,
      editing: draft.editing !== null,
      sendChoices:
        turnRunning && !draft.editing
          ? sendModeChoices({ stopping, queueFull: isQueueFull(queued, summary?.queue?.cap) })
          : [],
      commands: summary?.available_commands ?? [],
      // A saved selection takes effect with the next message, so it is what the user sends to.
      runtime: runtime.next ?? runtime.current ?? null,
      contextPercent,
      onChangeText: text => {
        composer.setText(text);
        store.clearFeedback();
      },
      onPickCommand: command => composer.setText(`${commandToken(command)} `),
      onOpenRuntime: canOpenRuntime ? openRuntime : undefined,
      onQueueAction: queueAction,
      onCancelEdit: composer.endEdit,
      onRemoveQuote: () => composer.setQuote(null),
      onAttach: source => void attach(source),
      onRemoveImage: composer.removeImage,
      onRetryImage: composer.retryImage,
      onSend: send,
      onStop: stop,
    },
  };
}
