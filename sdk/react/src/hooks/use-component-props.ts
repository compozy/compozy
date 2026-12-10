import { use } from "react";

import { ComponentPropsContext } from "../transcript/component-props-context.js";

/**
 * The props of the rendering transcript component. They are the bound tool's `structured`
 * result, or the arguments an agent passed. The snapshot render and the live session see the
 * same props.
 */
export function useComponentProps<Props extends object = Record<string, unknown>>(): Props {
  const props = use(ComponentPropsContext);
  if (!props) {
    throw new Error("useComponentProps must run inside a transcript component");
  }
  return props as Props;
}
