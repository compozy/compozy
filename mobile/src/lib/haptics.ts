import * as Haptics from "expo-haptics";

/**
 * `selection` answers a choice in a menu or a segmented control. `success` and `error` answer a
 * request that the user just decided. Nothing else in the app vibrates.
 */
export type HapticKind = "selection" | "success" | "error";

const PLAY: Record<HapticKind, () => Promise<void>> = {
  selection: () => Haptics.selectionAsync(),
  success: () => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success),
  error: () => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error),
};

/** Plays one short haptic. A phone without the hardware stays silent, so a caller never waits. */
export function haptic(kind: HapticKind): void {
  PLAY[kind]().catch(() => undefined);
}
