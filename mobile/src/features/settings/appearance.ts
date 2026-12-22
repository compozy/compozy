import { useState } from "react";
import { Uniwind } from "uniwind";

import { useDataSource } from "@/data/data-source-context";
import type { KeyValueStore } from "@/data/key-value-store";

/** `system` follows the phone. The words are the ones of the desktop app. */
export const APPEARANCES = ["system", "light", "dark"] as const;

export type AppearanceMode = (typeof APPEARANCES)[number];

const KEY_APPEARANCE = "appearance";

export function readAppearance(preferences: Pick<KeyValueStore, "getString">): AppearanceMode {
  const saved = preferences.getString(KEY_APPEARANCE);
  return APPEARANCES.find(mode => mode === saved) ?? "system";
}

/** Runs before the first render, so the app never opens in the other theme. */
export function applySavedAppearance(preferences: Pick<KeyValueStore, "getString">): void {
  const saved = readAppearance(preferences);
  // The app starts in the system theme by itself.
  if (saved !== "system") Uniwind.setTheme(saved);
}

/** The theme of the app and its change. Uniwind also tells the system, for alerts and sheets. */
export function useAppearance() {
  const { preferences } = useDataSource();
  const [mode, setMode] = useState(() => readAppearance(preferences));
  const change = (next: AppearanceMode) => {
    setMode(next);
    preferences.set(KEY_APPEARANCE, next);
    Uniwind.setTheme(next);
  };
  return { mode, change };
}
