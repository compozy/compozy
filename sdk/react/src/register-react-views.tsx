import type { Extension, ViewOpenRequest } from "@compozy/extension-sdk";
import { createElement } from "react";
import type { ComponentType } from "react";

import { mountReactViewSurface } from "./view-provider-host.js";
import { ViewRenderer } from "./view-renderer.js";
import type { ViewRendererOptions } from "./view-renderer.js";

export type ReactViewComponent = ComponentType<Record<string, unknown>>;
export type ReactViewMap = Record<string, ReactViewComponent>;

export interface RegisterReactViewsOptions {
  diagnostics?: ViewRendererOptions["diagnostics"];
  now?: ViewRendererOptions["now"];
  scheduleFrame?: ViewRendererOptions["scheduleFrame"];
  starvationBudgetMS?: number;
}

export function registerReactViews(
  extension: Extension,
  views: ReactViewMap,
  options: RegisterReactViewsOptions = {}
): Extension {
  if (!extension.definition.permissions?.requires?.includes("view/patch")) {
    const message = "Declare view/patch to publish React view updates between events.";
    if (options.diagnostics) options.diagnostics.warn(message);
    else console.warn(message);
  }
  return mountReactViewSurface(extension, "cmd_palette", (request, context) => ({
    element: createElement(resolveView(views, request), request.args ?? {}),
    renderer: new ViewRenderer({
      viewSession: request.view_session,
      viewID: request.view,
      ...context,
      ...rendererOptions(options),
    }),
  }));
}

/** The renderer options shared by palette views and live transcript components. */
export function rendererOptions(
  options: RegisterReactViewsOptions
): Pick<ViewRendererOptions, "diagnostics" | "now" | "scheduleFrame" | "starvationBudgetMS"> {
  return {
    ...(options.diagnostics ? { diagnostics: options.diagnostics } : {}),
    ...(options.now ? { now: options.now } : {}),
    ...(options.scheduleFrame ? { scheduleFrame: options.scheduleFrame } : {}),
    ...(options.starvationBudgetMS === undefined
      ? {}
      : { starvationBudgetMS: options.starvationBudgetMS }),
  };
}

function resolveView(views: ReactViewMap, request: ViewOpenRequest): ReactViewComponent {
  const shortID = request.view.split(".").at(-1) ?? request.view;
  const component = views[request.view] ?? views[shortID];
  if (!component) {
    throw new Error(`React view is not registered: ${request.view}`);
  }
  return component;
}
