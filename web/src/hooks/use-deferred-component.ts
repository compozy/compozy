import { useEffect, useState, type ComponentType } from "react";

/** A component in its own chunk, and what is known of that chunk now. */
interface DeferredComponentSource<Props extends object> {
  /** The component, once its chunk is loaded. */
  loaded: () => ComponentType<Props> | null;
  /** Loads the chunk, or joins the load that is on its way. */
  load: () => Promise<ComponentType<Props>>;
}

interface DeferredComponentState<Props extends object> {
  component: ComponentType<Props> | null;
  failure: { error: unknown } | null;
}

/**
 * The component of `source`: at once when its chunk is loaded, else `null` until it arrives. A load
 * that fails is thrown in render, for the nearest error boundary.
 */
export function useDeferredComponent<Props extends object>(
  source: DeferredComponentSource<Props>
): { component: ComponentType<Props> | null } {
  const [{ component, failure }, setState] = useState<DeferredComponentState<Props>>(() => ({
    component: source.loaded(),
    failure: null,
  }));
  useEffect(() => {
    if (component !== null) return undefined;
    let active = true;
    source.load().then(
      loaded => {
        if (active) setState({ component: loaded, failure: null });
      },
      (error: unknown) => {
        if (active) setState({ component: null, failure: { error } });
      }
    );
    return () => {
      active = false;
    };
  }, [component, source]);
  if (failure !== null) throw failure.error;
  return { component };
}
