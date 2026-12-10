import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent, useRef, useState, type RefObject } from "react";

import { createStreamEventSource, type StreamEventSource } from "@/lib/ticketed-event-source";

import {
  closePanelViewSession,
  openSessionPanel,
  PANEL_FRAME_EVENT,
  panelViewStreamURL,
  sendPanelViewEvent,
  SessionPanelApiError,
  type PanelScope,
} from "../adapters/session-panels-api";
import {
  PANEL_RESYNC_ATTEMPTS,
  panelFailure,
  panelReconnectDelay,
  type PanelSessionContext,
} from "../lib/panel-session";
import { createPanelSessionStore, type PanelSessionStore } from "../stores/panel-session-store";
import {
  PANEL_HOST_CAPABILITIES,
  PANEL_PROTOCOL_VERSION,
  type PanelOpenRequest,
  type PanelViewFrame,
} from "../types";

/** Control events that the daemon accepts whatever the program declares (`_dx.md` "Transport"). */
const CONTROL_HANDLERS = new Set(["resync", "visibility"]);

interface ViewSessionIdentity {
  epoch: number;
  viewSession: string;
  streamToken: string;
  attachment: PanelAttachment;
}

interface PanelAttachment {
  token: string;
  /** Retire an attachment created for this panel. Borrowed desktop attachments stay registered. */
  release?: () => void;
}

export type AcquirePanelAttachment = (
  scope: PanelScope,
  fresh: boolean
) => Promise<PanelAttachment>;

export interface UsePanelConnectionInput {
  scope: PanelScope;
  panelId: string;
  acquireAttachment: AcquirePanelAttachment;
  /** The block types this host draws; the program may fall back for the others. */
  blocks: readonly string[];
  eventSourceFactory?: (url: string) => StreamEventSource;
}

export interface UsePanelConnectionResult {
  store: PanelSessionStore;
  state: PanelSessionContext;
  /** Sends a program event; a handler the latest frame did not declare is dropped. */
  sendEvent: (handler: string, args?: readonly unknown[]) => void;
  retry: () => void;
  /** `action_stale`: ask for a full tree under a new revision. */
  reload: () => void;
}

interface PanelEventTarget {
  store: PanelSessionStore;
  sessionRef: RefObject<ViewSessionIdentity | null>;
  seqRef: RefObject<number>;
}

/**
 * Posts one program or control event under the drawn revision. A program handler that the latest
 * frame did not declare is dropped. A failed `resync` moves the store to its backoff wait.
 */
function postPanelEvent(
  { store, sessionRef, seqRef }: PanelEventTarget,
  handler: string,
  args: readonly unknown[]
): void {
  const identity = sessionRef.current;
  const current = store.getSnapshot().context;
  if (!identity || !current.snapshot) return;
  if (!CONTROL_HANDLERS.has(handler) && !current.handlers.includes(handler)) return;
  seqRef.current += 1;
  const event = {
    handler,
    args: [...args],
    revision: current.snapshot.revision,
    seq: seqRef.current,
  };
  void sendPanelViewEvent(identity.viewSession, identity.attachment.token, event).catch(() => {
    if (handler === "resync") store.trigger.resyncFailed();
  });
}

async function openPanelWithAttachment(
  scope: PanelScope,
  panelId: string,
  request: Omit<PanelOpenRequest, "attachment_token">,
  acquireAttachment: AcquirePanelAttachment,
  signal: AbortSignal
) {
  const open = async (fresh: boolean) => {
    const attachment = await acquireAttachment(scope, fresh);
    try {
      signal.throwIfAborted();
      const response = await openSessionPanel(
        scope,
        panelId,
        { ...request, attachment_token: attachment.token },
        signal
      );
      return { response, attachment };
    } catch (error) {
      attachment.release?.();
      throw error;
    }
  };
  try {
    return await open(false);
  } catch (error) {
    if (
      signal.aborted ||
      !(error instanceof SessionPanelApiError) ||
      error.status !== 401 ||
      error.code !== "attachment_token_invalid"
    ) {
      throw error;
    }
    return open(true);
  }
}

/**
 * One open panel's view session (ADR-006): open with the host's capabilities, follow the frame
 * stream, ask for a full tree on a gap, and reopen after a dropped stream with a quiet cue.
 */
export function usePanelConnection(input: UsePanelConnectionInput): UsePanelConnectionResult {
  const { scope, panelId, acquireAttachment, blocks, eventSourceFactory } = input;
  const { workspaceId, sessionId, profile } = scope;
  const [store] = useState(createPanelSessionStore);
  const state = useSelector(store, snapshot => snapshot.context);
  const [session, setSession] = useState<ViewSessionIdentity | null>(null);
  const sessionRef = useRef<ViewSessionIdentity | null>(null);
  const seqRef = useRef(0);
  const blockList = blocks.join(",");

  useEffect(() => {
    const epoch = store.getSnapshot().context.openEpoch;
    const controller = new AbortController();
    let opened: ViewSessionIdentity | null = null;
    const close = ({ viewSession, attachment }: ViewSessionIdentity) => {
      void closePanelViewSession(viewSession, attachment.token)
        .catch(() => undefined)
        .finally(attachment.release);
    };
    void openPanelWithAttachment(
      { workspaceId, sessionId, profile },
      panelId,
      {
        protocol_version: PANEL_PROTOCOL_VERSION,
        capabilities: [...PANEL_HOST_CAPABILITIES],
        blocks: blockList === "" ? [] : blockList.split(","),
      },
      acquireAttachment,
      controller.signal
    )
      .then(({ response, attachment }) => {
        const identity = {
          epoch,
          viewSession: response.view_session,
          streamToken: response.stream_token,
          attachment,
        };
        if (controller.signal.aborted) {
          close(identity);
          return;
        }
        opened = identity;
        sessionRef.current = opened;
        seqRef.current = 0;
        setSession(opened);
        store.trigger.opened({ frame: response.first_frame, missing: response.missing });
      })
      .catch(error => {
        if (controller.signal.aborted) return;
        store.trigger.openFailed({ failure: panelFailure(error) });
      });
    return () => {
      controller.abort();
      setSession(null);
      if (sessionRef.current === opened) sessionRef.current = null;
      if (opened) close(opened);
    };
  }, [
    acquireAttachment,
    blockList,
    panelId,
    profile,
    sessionId,
    workspaceId,
    state.openEpoch,
    store,
  ]);

  useEffect(() => {
    if (!session) return undefined;
    const source = (eventSourceFactory ?? createStreamEventSource)(
      panelViewStreamURL(session.viewSession, session.streamToken)
    );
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
  }, [eventSourceFactory, session, store]);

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

  const sendEvent = (handler: string, args: readonly unknown[] = []): void =>
    postPanelEvent({ store, sessionRef, seqRef }, handler, args);

  // A gap asks the daemon for a full tree once per gap.
  useEffect(() => {
    if (state.resync !== "needed" || !session) return;
    store.trigger.resyncSent();
    postPanelEvent({ store, sessionRef, seqRef }, "resync", []);
  }, [session, state.resync, store]);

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
      postPanelEvent({ store, sessionRef, seqRef }, "visibility", [!document.hidden]);
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, [session, store]);

  return {
    store,
    state,
    sendEvent,
    retry: () => store.trigger.retryRequested(),
    reload: () => store.trigger.reloadRequested(),
  };
}
