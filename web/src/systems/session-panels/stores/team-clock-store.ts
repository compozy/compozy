import { createStoreLogic } from "@xstate/store";

/** The program ends the range of an open run at its last full minute. */
const RANGE_STEP_MS = 60_000;

interface TeamClockContext {
  /** How much later the clock of the program is than the clock of the browser. */
  offset: number;
}

/**
 * The program does not send its time. When `newest` arrives, that time is between `newest` and the end
 * of the same minute. A browser clock in that minute is right.
 */
export const teamClockLogic = createStoreLogic({
  context: (): TeamClockContext => ({ offset: 0 }),
  on: {
    timeArrived: ({ offset }, { newest, browser }: { newest: number; browser: number }) => {
      const least = newest - browser;
      return { offset: Math.min(Math.max(offset, least), least + RANGE_STEP_MS) };
    },
  },
});
