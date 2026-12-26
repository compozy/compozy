import { getLocale } from "@compozy/i18n";
import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent, useId, useRef, useState, type RefObject } from "react";

import { clientID } from "@/lib/api-client";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { createStreamEventSource, type StreamEventSource } from "@/lib/ticketed-event-source";

import {
  closePanelViewSession,
  openSessionPanel,
  PANEL_FRAME_EVENT,
  panelViewStreamURL,
  sendPanelViewEvent,
  type PanelScope,
} from "../adapters/session-panels-api";
import { SessionPanelApiError } from "../lib/panel-api-error";
import {
  PANEL_RESYNC_ATTEMPTS,
  panelFailure,
  panelReconnectDelay,
  type PanelSessionContext,
} from "../lib/panel-session";
import { createPanelSessionStore, type PanelSessionStore } from "../stores/panel-session-store";
import { PANEL_HOST_CAPABILITIES, PANEL_PROTOCOL_VERSION, type PanelViewFrame } from "../types";

/** Control events that the daemon accepts whatever the program declares (`_dx.md` "Transport"). */
const pendingCloses = new Map<string, Promise<void>>();

const CONTROL_HANDLERS = new Set(["resync", "visibility"]);

interface ViewSessionIdentity {
  epoch: number;
  viewSession: string;
  streamToken: string;
}

interface PanelAttachment {
  workspace: string;
  token: string;
}

/**
 * The local client attachment that proves a panel host. A remote computer's session needs none: the
 * remote daemon binds its panels to the bridged device.
 */
export interface PanelAttachmentSource {
  current: PanelAttachment | null;
  unavailableMessage?: string;
  readCurrent?: () => PanelAttachment | null;
  recover?: (rejectedToken: string) => void;
}

export interface UsePanelConnectionInput {
  scope: PanelScope;
  panelId: string;
  attachment: PanelAttachmentSource;
  /** The block types this host draws; the program may fall back for the others. */
  blocks: readonly string[];
  eventSourceFactory?: (url: string) => StreamEventSource;
}

/**
 * Resolves to true when the daemon admits the event. The program holds one thing in each `slot`, so
 * a later event of the slot ends the retry of an earlier one, whatever they refer to.
 */
export type SendPanelEvent = (
  handler: string,
  args?: readonly unknown[],
  slot?: string
) => Promise<boolean>;

export interface UsePanelConnectionResult {
  store: PanelSessionStore;
  state: PanelSessionContext;
  viewSession?: string;
  /** Sends a program event; a handler the latest frame did not declare is dropped. */
  sendEvent: (handler: string, args?: readonly unknown[]) => void;
  trySendEvent: SendPanelEvent;
  retry: () => void;
  /** `action_stale`: ask for a full tree under a new revision. */
  reload: () => void;
}

/** Sends of one event. A frame that arrives first makes the revision of the event old. */
const EVENT_ATTEMPTS = 3;
const EVENT_RETRY_MS = 150;

/** The daemon refused the event before the program got it, so the same event can go again. */
function refusedBeforeAdmission(error: unknown): boolean {
  return error instanceof SessionPanelApiError && (error.status === 400 || error.status === 409);
}

/** A later event with the same slot, or with the same handler and target, replaces an earlier one. */
function eventTarget(handler: string, args: readonly unknown[], slot?: string): string {
  if (slot) return `slot:${slot}`;
  const target = args[0] as { block?: unknown; ref?: unknown } | null | undefined;
  return `${handler}:${String(target?.block ?? target?.ref ?? "")}`;
}

interface PanelEventTarget {
  store: PanelSessionStore;
  sessionRef: RefObject<ViewSessionIdentity | null>;
  seqRef: RefObject<number>;
  /** The last event of each slot, or of each handler and target. */
  latestRef: RefObject<Map<string, symbol>>;
  recoverEvent: (error: unknown, identity: ViewSessionIdentity, proof: string) => void;
  attachmentToken: string;
  computerId?: ComputerId;
}

/**
 * Posts one program or control event under the drawn revision. A program handler that the latest
 * frame did not declare is dropped. A failed `resync` moves the store to its backoff wait. An event
 * that lost against a new frame goes again: without its answer, a deferred tab stays empty.
 */
async function postPanelEvent(
  target: PanelEventTarget,
  handler: string,
  args: readonly unknown[],
  slot?: string
): Promise<boolean> {
  const { store, sessionRef, seqRef, latestRef, attachmentToken, computerId, recoverEvent } =
    target;
  const identity = sessionRef.current;
  const control = CONTROL_HANDLERS.has(handler);
  const key = eventTarget(handler, args, slot);
  const mark = Symbol(key);
  latestRef.current.set(key, mark);
  for (let attempt = 1; ; attempt += 1) {
    const current = store.getSnapshot().context;
    if (!identity || sessionRef.current !== identity || !current.snapshot) return false;
    if (!control && !current.handlers.includes(handler)) return false;
    seqRef.current += 1;
    const event = {
      handler,
      args: [...args],
      revision: current.snapshot.revision,
      seq: seqRef.current,
    };
    const error = await sendPanelViewEvent(
      identity.viewSession,
      attachmentToken,
      event,
      undefined,
      computerId
    ).then(
      () => null,
      (reason: unknown) => reason ?? new Error("The panel did not accept the event.")
    );
    if (error === null) return true;
    if (control || attempt === EVENT_ATTEMPTS || !refusedBeforeAdmission(error)) {
      recoverEvent(error, identity, attachmentToken);
      if (handler === "resync") store.trigger.resyncFailed();
      return false;
    }
    await new Promise(resolve => window.setTimeout(resolve, EVENT_RETRY_MS * attempt));
    if (latestRef.current.get(key) !== mark) return false;
  }
}

/**
 * One open panel's view session (ADR-006): open with the host's capabilities, follow the frame
 * stream, ask for a full tree on a gap, and reopen after a dropped stream with a quiet cue.
 */
export function usePanelConnection(input: UsePanelConnectionInput): UsePanelConnectionResult {
  const { scope, panelId, attachment, blocks, eventSourceFactory } = input;
  const { readCurrent, recover, unavailableMessage } = attachment;
  const attachmentWorkspace = attachment.current?.workspace ?? "";
  const attachmentToken = attachment.current?.token ?? "";
  const { workspaceId, sessionId, profile, computerId } = scope;
  const remote = isRemoteComputerId(computerId);
  const mountId = useId();
  // Every page of one controller shares its remote device, so a remote host also names its page.
  const hostId = remote ? `${clientID}:${mountId}` : mountId;
  const [store] = useState(createPanelSessionStore);
  const state = useSelector(store, snapshot => snapshot.context);
  const [session, setSession] = useState<ViewSessionIdentity | null>(null);
  const sessionRef = useRef<ViewSessionIdentity | null>(null);
  const seqRef = useRef(0);
  const latestRef = useRef(new Map<string, symbol>());
  const sequencedView = useRef<string | null>(null);
  const recoveryRequested = useRef(false);
  const eventRecoveryToken = useRef("");
  const deferredClose = useRef<{ key: string; viewSession: string } | null>(null);
  const recoverEvent = (error: unknown, identity: ViewSessionIdentity, proof: string) => {
    // A local host recovers once per rejected token. A remote view has no token, so it recovers
    // once per view session.
    const refusal = remote ? identity.viewSession : proof;
    if (
      sessionRef.current !== identity ||
      !(error instanceof SessionPanelApiError) ||
      error.status !== 403 ||
      error.code !== "session_forbidden" ||
      eventRecoveryToken.current === refusal
    )
      return;
    eventRecoveryToken.current = refusal;
    recover?.(proof);
    store.trigger.streamLost();
  };
  const blockList = blocks.join(",");

  useEffect(() => {
    const epoch = store.getSnapshot().context.openEpoch;
    if (!remote && attachmentToken === "") {
      store.trigger.openFailed({
        failure: {
          code: unavailableMessage ? "profile_switch_required" : "not_connected",
          ...(unavailableMessage ? { message: unavailableMessage } : {}),
          details: {},
        },
      });
      return undefined;
    }
    const key = JSON.stringify([
      computerId,
      attachmentWorkspace,
      workspaceId,
      profile,
      sessionId,
      panelId,
    ]);
    const controller = new AbortController();
    let opened: ViewSessionIdentity | null = null;
    const close = (viewSession: string) => {
      const latest = readCurrent?.();
      const proof = latest?.workspace === attachmentWorkspace ? latest.token : attachmentToken;
      // Registration clears the old client before it publishes the new proof. A DELETE with
      // the rejected proof leaves the old view alive, so the next open would replay it.
      if (!remote && proof === eventRecoveryToken.current) {
        deferredClose.current = { key, viewSession };
        return Promise.resolve();
      }
      return closePanelViewSession(viewSession, proof, AbortSignal.timeout(5000), computerId).catch(
        () => undefined
      );
    };
    const previousClose = pendingCloses.get(key);
    const open = async () => {
      await previousClose;
      controller.signal.throwIfAborted();
      const retired = deferredClose.current;
      if (retired?.key === key && attachmentToken !== eventRecoveryToken.current) {
        await closePanelViewSession(
          retired.viewSession,
          attachmentToken,
          controller.signal,
          computerId
        );
        controller.signal.throwIfAborted();
        deferredClose.current = null;
      }
      return openSessionPanel(
        { workspaceId, sessionId, profile, computerId },
        panelId,
        {
          attachment_token: attachmentToken,
          host_id: hostId,
          protocol_version: PANEL_PROTOCOL_VERSION,
          // Sample once per connection. Changing the host language must not close a live view.
          capabilities: [
            ...PANEL_HOST_CAPABILITIES,
            ...(getLocale() === "pt-BR" ? ["locale:pt-BR"] : []),
          ],
          blocks: blockList === "" ? [] : blockList.split(","),
        },
        attachmentWorkspace,
        controller.signal
      );
    };
    const connection = open()
      .then(response => {
        if (controller.signal.aborted) {
          return close(response.view_session);
        }
        opened = {
          epoch,
          viewSession: response.view_session,
          streamToken: response.stream_token,
        };
        sessionRef.current = opened;
        if (sequencedView.current !== opened.viewSession) {
          sequencedView.current = opened.viewSession;
          seqRef.current = 0;
        }
        seqRef.current = Math.max(seqRef.current, response.last_event_seq ?? 0);
        recoveryRequested.current = false;
        setSession(opened);
        store.trigger.opened({ frame: response.first_frame, missing: response.missing });
      })
      .catch(error => {
        if (controller.signal.aborted) return;
        if (
          !recoveryRequested.current &&
          error instanceof SessionPanelApiError &&
          error.status === 401 &&
          error.code === "attachment_token_invalid" &&
          recover
        ) {
          recoveryRequested.current = true;
          recover(attachmentToken);
        }
        store.trigger.openFailed({ failure: panelFailure(error) });
      });
    return () => {
      controller.abort();
      setSession(null);
      if (sessionRef.current === opened) sessionRef.current = null;
      const cleanup = opened ? close(opened.viewSession) : connection;
      pendingCloses.set(key, cleanup);
      void cleanup.finally(() => {
        if (pendingCloses.get(key) === cleanup) pendingCloses.delete(key);
      });
    };
  }, [
    attachmentToken,
    attachmentWorkspace,
    blockList,
    computerId,
    hostId,
    panelId,
    profile,
    readCurrent,
    recover,
    remote,
    sessionId,
    workspaceId,
    unavailableMessage,
    state.openEpoch,
    store,
  ]);

  useEffect(() => {
    if (!session) return undefined;
    const url = panelViewStreamURL(session.viewSession, session.streamToken, computerId);
    const source = eventSourceFactory
      ? eventSourceFactory(url)
      : createStreamEventSource(url, { transport: "websocket" });
    const identity = session;
    const live = () =>
      sessionRef.current === identity && identity.epoch === store.getSnapshot().context.openEpoch;
    const onFrame = (event: Event) => {
      if (!(event instanceof MessageEvent) || !live()) return;
      let frame: PanelViewFrame;
      try {
        frame = JSON.parse(String(event.data)) as PanelViewFrame;
      } catch {
        // An unreadable frame is a gap: keep the tree and ask for a full one.
        store.trigger.reloadRequested();
        return;
      }
      if (frame.view_session !== identity.viewSession) return;
      store.trigger.frameReceived({ frame });
    };
    source.addEventListener(PANEL_FRAME_EVENT, onFrame);
    source.onerror = () => {
      if (!live()) return;
      source.close();
      store.trigger.streamLost();
    };
    return () => {
      source.removeEventListener(PANEL_FRAME_EVENT, onFrame);
      source.close();
    };
  }, [computerId, eventSourceFactory, session, store]);

  // A dropped stream reopens the view session on a short backoff; the tree stays drawn.
  const requestReopen = useEffectEvent(() => store.trigger.reopenRequested());
  useEffect(() => {
    if (state.phase !== "reconnecting") return undefined;
    const timer = window.setTimeout(
      () => requestReopen(),
      panelReconnectDelay(state.reconnectAttempts)
    );
    return () => window.clearTimeout(timer);
  }, [state.phase, state.reconnectAttempts]);

  const onEventRefusal = useEffectEvent(recoverEvent);
  const trySendEvent: SendPanelEvent = (handler, args = [], slot) =>
    postPanelEvent(
      { store, sessionRef, seqRef, latestRef, attachmentToken, computerId, recoverEvent },
      handler,
      args,
      slot
    );
  const sendEvent = (handler: string, args: readonly unknown[] = []): void => {
    void trySendEvent(handler, args);
  };

  // A gap asks the daemon for a full tree once per gap.
  useEffect(() => {
    if (state.resync !== "needed" || !session) return;
    store.trigger.resyncSent();
    void postPanelEvent(
      {
        store,
        sessionRef,
        seqRef,
        latestRef,
        attachmentToken,
        computerId,
        recoverEvent: (error, identity, proof) => onEventRefusal(error, identity, proof),
      },
      "resync",
      []
    );
  }, [attachmentToken, computerId, session, state.resync, store]);

  // A failed ask waits on a short backoff before the next one; after the last attempt the panel
  // waits for a new gap, a reload or a reconnect (F1-10).
  const retryResync = useEffectEvent(() => store.trigger.resyncRetried());
  useEffect(() => {
    if (state.resync !== "waiting" || state.resyncAttempts >= PANEL_RESYNC_ATTEMPTS) {
      return undefined;
    }
    const timer = window.setTimeout(
      () => retryResync(),
      panelReconnectDelay(state.resyncAttempts - 1)
    );
    return () => window.clearTimeout(timer);
  }, [state.resync, state.resyncAttempts]);

  useEffect(() => {
    if (!session || typeof document === "undefined") return undefined;
    const onVisibility = () =>
      void postPanelEvent(
        {
          store,
          sessionRef,
          seqRef,
          latestRef,
          attachmentToken,
          computerId,
          recoverEvent: (error, identity, proof) => onEventRefusal(error, identity, proof),
        },
        "visibility",
        [!document.hidden]
      );
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, [attachmentToken, computerId, session, store]);

  return {
    store,
    state,
    viewSession: session?.viewSession,
    sendEvent,
    trySendEvent,
    retry: () => {
      recoveryRequested.current = false;
      store.trigger.retryRequested();
    },
    reload: () => store.trigger.reloadRequested(),
  };
}
