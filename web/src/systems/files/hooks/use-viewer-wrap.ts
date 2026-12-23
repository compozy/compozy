import { createStoreLogic } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";
import { useSelector } from "@xstate/store-react";

export const VIEWER_WRAP_STORAGE_KEY = "compozy:files:viewer-wrap:v1";

interface ViewerWrapContext {
  wrap: boolean;
}

function mergeWrap(
  persisted: Partial<ViewerWrapContext>,
  current: ViewerWrapContext
): ViewerWrapContext {
  return { wrap: typeof persisted.wrap === "boolean" ? persisted.wrap : current.wrap };
}

const viewerWrapLogic = createStoreLogic({
  context: (): ViewerWrapContext => ({ wrap: false }),
  on: {
    wrapChanged: (_context, event: { wrap: boolean }) => ({ wrap: event.wrap }),
  },
});

export const viewerWrapStore = viewerWrapLogic
  .createStore()
  .with(persist({ name: VIEWER_WRAP_STORAGE_KEY, merge: mergeWrap }));

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === VIEWER_WRAP_STORAGE_KEY) void rehydrateStore(viewerWrapStore);
  });
}

function setViewerWrap(wrap: boolean): void {
  viewerWrapStore.trigger.wrapChanged({ wrap });
}

/** Whether the code viewer wraps long lines, saved for every file, and its setter. */
export function useViewerWrap(): [boolean, (wrap: boolean) => void] {
  return [useSelector(viewerWrapStore, snapshot => snapshot.context.wrap), setViewerWrap];
}
