import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { createStreamWebSocket } from "@/lib/ticketed-web-socket";

/** The slice of a WebSocket the window-manager stream drives (tests inject fakes). */
export interface WindowManagerSocket {
  close: () => void;
  send: (data: string) => void;
  onopen: ((event: Event) => void) | null;
  onmessage: ((event: MessageEvent<unknown>) => void) | null;
  onclose: ((event: CloseEvent) => void) | null;
  onerror: ((event: Event) => void) | null;
}

export type WindowManagerSocketFactory = (url: string) => WindowManagerSocket;

export function browserWindowManagerSocket(url: string): WindowManagerSocket {
  return createStreamWebSocket(url);
}

export interface BoundWindowManagerSocket {
  bindingKey: string;
  ready: boolean;
  socket: WindowManagerSocket;
  /** Reports a client-side stream failure and reconnects for a fresh fence snapshot. */
  recover: (cause: Error) => void;
}

export function refreshWindowManagerContext(
  bound: BoundWindowManagerSocket | null,
  bindingKey: string | null,
  clientContextFrame: string | null
): void {
  if (
    bound === null ||
    !bound.ready ||
    bindingKey === null ||
    bound.bindingKey !== bindingKey ||
    clientContextFrame === null
  ) {
    return;
  }
  try {
    bound.socket.send(clientContextFrame);
  } catch (cause) {
    bound.recover(
      cause instanceof Error
        ? cause
        : new Error(
            m.shell_commands_unable_to_refresh_the_client_context({}, { locale: getLocale() })
          )
    );
  }
}
