import { TRANSCRIPT_VIEW_SURFACE, type Extension } from "@compozy/extension-sdk";
import { createElement } from "react";
import type { ComponentType, ReactElement } from "react";

import { rendererOptions } from "../register-react-views.js";
import type { RegisterReactViewsOptions } from "../register-react-views.js";
import { isRecord } from "../serialization-utils.js";
import { mountReactViewSurface } from "../view-provider-host.js";
import { ViewRenderer } from "../view-renderer.js";
import { ComponentPropsContext } from "./component-props-context.js";
import { TRANSCRIPT_FRAME_FORMAT } from "./frame-format.js";
import { renderTranscriptSnapshot } from "./snapshot.js";

export type ReactTranscriptComponent = ComponentType<Record<string, unknown>>;
/** React transcript components by manifest component `id`. */
export type ReactTranscriptComponentMap = Record<string, ReactTranscriptComponent>;
export type RegisterReactComponentsOptions = RegisterReactViewsOptions;

/**
 * Registers React transcript components. Each one renders the persisted snapshot through
 * `component/render`. A component declared `live = true` also serves view sessions while its
 * card is visible: re-renders publish frames, and `<Action onAction>` handlers run here.
 */
export function registerReactComponents(
  extension: Extension,
  components: ReactTranscriptComponentMap,
  options: RegisterReactComponentsOptions = {}
): Extension {
  for (const [id, component] of Object.entries(components)) {
    extension.component<Record<string, unknown>>(id, props =>
      renderTranscriptSnapshot(componentElement(component, props))
    );
  }
  return mountReactViewSurface(extension, TRANSCRIPT_VIEW_SURFACE, (request, context) => {
    const id = request.component ?? request.view;
    const component = components[id];
    if (!component) {
      throw new Error(`React transcript component is not registered: ${id}`);
    }
    return {
      element: componentElement(component, isRecord(request.props) ? request.props : {}),
      renderer: new ViewRenderer({
        viewSession: request.view_session,
        viewID: id,
        format: TRANSCRIPT_FRAME_FORMAT,
        ...context,
        ...rendererOptions(options),
      }),
    };
  });
}

function componentElement(
  component: ReactTranscriptComponent,
  props: Readonly<Record<string, unknown>>
): ReactElement {
  return createElement(ComponentPropsContext, { value: props }, createElement(component, props));
}
