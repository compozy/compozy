import { createStore } from "@xstate/store";

/** Which catalog streams answer now. A list polls only while its stream does not. */
export const browserCatalogStore = createStore({
  context: { live: {} as Readonly<Record<string, true>> },
  on: {
    streamReady: (context, event: { key: string }) =>
      context.live[event.key] ? context : { live: { ...context.live, [event.key]: true as const } },
    streamLost: (context, event: { key: string }) => {
      if (!context.live[event.key]) return context;
      const { [event.key]: _lost, ...live } = context.live;
      return { live };
    },
  },
});
