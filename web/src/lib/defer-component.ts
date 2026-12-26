import { createElement, type ComponentType, type FunctionComponent } from "react";

import { useDeferredComponent } from "@/hooks/use-deferred-component";

/** Renders nothing until its chunk arrives. `load` warms the chunk before the first render. */
export interface DeferredComponent<Props extends object> extends FunctionComponent<Props> {
  load: () => Promise<ComponentType<Props>>;
  loaded: () => ComponentType<Props> | null;
}

/**
 * A component that has its own chunk and mounts from state. Use it in place of `React.lazy` for a
 * dialog or an overlay: React can hold a Suspense fallback for 300 ms after the import resolves,
 * and it never repeats an import that failed. Here a loaded component mounts with its host, and
 * the next mount asks for a failed chunk again.
 */
export function deferComponent<Props extends object>(
  importComponent: () => Promise<ComponentType<Props>>
): DeferredComponent<Props> {
  let component: ComponentType<Props> | null = null;
  let pending: Promise<ComponentType<Props>> | null = null;
  const load = () => {
    pending ??= importComponent().then(
      loaded => {
        component = loaded;
        return loaded;
      },
      (error: unknown) => {
        pending = null;
        throw error;
      }
    );
    return pending;
  };
  const source = { loaded: () => component, load };

  function Deferred(props: Props) {
    const { component: Component } = useDeferredComponent(source);
    return Component === null ? null : createElement(Component, props);
  }
  return Object.assign(Deferred, source);
}
