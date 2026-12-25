import {
  registerViewProvider,
  TRANSCRIPT_VIEW_SURFACE,
  type Extension,
  type ViewFrame,
  type ViewOpenRequest,
} from "@compozy/extension-sdk";

import type { ReactElement } from "react";

import type { ViewRenderer } from "./view-renderer.js";

/** `view/open` surfaces a React extension can serve: palette views and live transcript cards. */
export type ReactViewSurface = "cmd_palette" | typeof TRANSCRIPT_VIEW_SURFACE;

export interface ReactViewOpenContext {
  signal: AbortSignal;
  publish: (frame: ViewFrame) => Promise<void>;
}

export interface ReactViewOpening {
  renderer: ViewRenderer;
  element: ReactElement;
}

/** Creates the renderer of one view session. The host opens, routes events to, and closes it. */
export type ReactViewOpener = (
  request: ViewOpenRequest,
  context: ReactViewOpenContext
) => ReactViewOpening;

interface ReactViewSession {
  renderer: ViewRenderer;
  controller: AbortController;
}

interface ReactViewHost {
  openers: Map<ReactViewSurface, ReactViewOpener>;
}

const hosts = new WeakMap<Extension, ReactViewHost>();

/**
 * Mounts the renderers of one surface on the extension's single `view.provider`. The first mount
 * registers the provider. `registerReactViews` and `registerReactComponents` can then share it.
 */
export function mountReactViewSurface(
  extension: Extension,
  surface: ReactViewSurface,
  opener: ReactViewOpener
): Extension {
  const host = hosts.get(extension) ?? registerHost(extension);
  if (host.openers.has(surface)) {
    throw new Error(`React ${surfaceLabel(surface)} are already registered`);
  }
  host.openers.set(surface, opener);
  return extension;
}

function registerHost(extension: Extension): ReactViewHost {
  const host: ReactViewHost = { openers: new Map() };
  const sessions = new Map<string, ReactViewSession>();
  registerViewProvider(extension, {
    open: (context, request) => {
      const surface = requestSurface(request);
      const opener = host.openers.get(surface);
      if (!opener) {
        throw new Error(`React ${surfaceLabel(surface)} are not registered`);
      }
      const controller = new AbortController();
      const { renderer, element } = opener(request, {
        signal: controller.signal,
        publish: async frame => {
          await context.host.request("view/patch", frame);
        },
      });
      sessions.set(request.view_session, { renderer, controller });
      try {
        return renderer.open(element);
      } catch (error) {
        sessions.delete(request.view_session);
        controller.abort(error);
        renderer.close();
        throw error;
      }
    },
    event: async (context, request) => {
      const session = sessions.get(request.view_session);
      if (!session) {
        throw new Error(`view session is not open: ${request.view_session}`);
      }
      return await session.renderer.event(
        request.handler,
        request.args ?? [],
        request.seq,
        request.generation,
        context.signal,
        request.revision
      );
    },
    close: (_context, request) => {
      const session = sessions.get(request.view_session);
      sessions.delete(request.view_session);
      session?.controller.abort(new DOMException("View session closed", "AbortError"));
      session?.renderer.close();
    },
  });
  hosts.set(extension, host);
  return host;
}

function requestSurface(request: ViewOpenRequest): ReactViewSurface {
  return request.surface === TRANSCRIPT_VIEW_SURFACE ? TRANSCRIPT_VIEW_SURFACE : "cmd_palette";
}

function surfaceLabel(surface: ReactViewSurface): string {
  return surface === TRANSCRIPT_VIEW_SURFACE ? "transcript components" : "views";
}
