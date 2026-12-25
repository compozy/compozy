import { useState, useSyncExternalStore } from "react";
import { AppState } from "react-native";

function createFirstShow() {
  let shown = false;
  return {
    subscribe(onChange: () => void) {
      const subscription = AppState.addEventListener("change", onChange);
      return () => subscription.remove();
    },
    getSnapshot() {
      shown ||= AppState.currentState !== "background";
      return shown;
    },
  };
}

/**
 * False until the app is on the screen for the first time. iOS can start the app in the background
 * for a push. No screen shows then, so nothing must open a tunnel to each computer or start a poll.
 */
export function useShownOnce(): boolean {
  const [firstShow] = useState(createFirstShow);
  return useSyncExternalStore(firstShow.subscribe, firstShow.getSnapshot);
}
