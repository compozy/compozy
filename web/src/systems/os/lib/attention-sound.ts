/**
 * The single built-in attention chime.
 *
 * One sound per delivery batch and at most one chime per cooldown window —
 * closely spaced bursts must not become a chorus. Playback failure is silent
 * by contract: browser autoplay policy and a missing output device are both
 * ordinary conditions, not errors the operator can act on, and the visual
 * delivery already happened.
 */

const ATTENTION_SOUND_URL = "/sounds/attention.wav";

/** Minimum interval between chimes across closely spaced delivery batches. */
export const SOUND_COOLDOWN_MS = 10_000;

export interface AttentionSoundPlayer {
  play: () => void;
  /** Returns true when the cooldown window currently permits a sound, without spending it. */
  hasAllowance: () => boolean;
  /** Claims the single sound slot for the current cooldown window without playing in-app audio. */
  consumeAllowance: () => boolean;
}

export function createAttentionSoundPlayer(
  createAudio: (src: string) => HTMLAudioElement = src => new Audio(src),
  now: () => number = () => Date.now()
): AttentionSoundPlayer {
  let element: HTMLAudioElement | null = null;
  let lastPlayedAt = Number.NEGATIVE_INFINITY;
  const hasAllowance = () => now() - lastPlayedAt >= SOUND_COOLDOWN_MS;
  const consumeAllowance = () => {
    const current = now();
    if (current - lastPlayedAt < SOUND_COOLDOWN_MS) return false;
    lastPlayedAt = current;
    return true;
  };
  return {
    hasAllowance,
    consumeAllowance,
    play: () => {
      if (!consumeAllowance()) return;
      try {
        element ??= createAudio(ATTENTION_SOUND_URL);
        element.currentTime = 0;
        // `play()` rejects under autoplay policy; swallowing it is the whole
        // point — the operator never sees an error for a sound they did not ask
        // to hear, and the toast is already on screen.
        void element.play().catch(() => undefined);
      } catch {
        // A browser without audio support gets visual delivery only.
      }
    },
  };
}

export { ATTENTION_SOUND_URL };
