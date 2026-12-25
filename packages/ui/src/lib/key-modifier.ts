/** The modifier keys of a DOM or React keyboard event. */
export interface KeyModifierState {
  readonly altKey: boolean;
  readonly ctrlKey: boolean;
  readonly metaKey: boolean;
  readonly shiftKey: boolean;
}

/**
 * True when a modifier key is down. A widget that uses the plain arrow keys, Home or End returns
 * early on it, so a chord such as Control+Option+Left goes on to the shortcuts of the host.
 */
export function hasKeyModifier(event: KeyModifierState): boolean {
  return event.altKey || event.ctrlKey || event.metaKey || event.shiftKey;
}
