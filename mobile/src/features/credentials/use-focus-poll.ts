import { useFocusEffect } from "expo-router";
import { useCallback } from "react";
import { AppState } from "react-native";

/**
 * Reads when the screen opens, when the app returns, and again and again while the screen is
 * visible. `read` needs a stable identity: a new one starts again.
 */
export function useFocusPoll(read: () => void, everyMs: number): void {
  useFocusEffect(
    useCallback(() => {
      read();
      const timer = setInterval(() => {
        if (AppState.currentState !== "background") read();
      }, everyMs);
      const appState = AppState.addEventListener("change", next => {
        if (next === "active") read();
      });
      return () => {
        clearInterval(timer);
        appState.remove();
      };
    }, [read, everyMs])
  );
}
