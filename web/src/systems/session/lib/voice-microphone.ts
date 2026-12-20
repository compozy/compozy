import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
/** Where this browser remembers the microphone chosen for dictation; never a daemon key. */
export const MICROPHONE_STORAGE_KEY = "compozy.voice.microphone";

export interface MicrophoneOption {
  /** `deviceId`, or "" for whatever the browser and system treat as the default. */
  id: string;
  label: string;
}

export function savedMicrophoneId(): string {
  try {
    return window.localStorage.getItem(MICROPHONE_STORAGE_KEY) ?? "";
  } catch {
    return "";
  }
}

export function saveMicrophoneId(id: string): void {
  try {
    if (id === "") window.localStorage.removeItem(MICROPHONE_STORAGE_KEY);
    else window.localStorage.setItem(MICROPHONE_STORAGE_KEY, id);
  } catch (error) {
    console.warn("Failed to remember the dictation microphone", error);
  }
}

function constraints(id: string): MediaTrackConstraints {
  return {
    echoCancellation: true,
    noiseSuppression: true,
    ...(id === "" ? {} : { deviceId: { exact: id } }),
  };
}

function gone(error: unknown): boolean {
  return (
    error instanceof DOMException &&
    (error.name === "OverconstrainedError" || error.name === "NotFoundError")
  );
}

/**
 * Opens the chosen microphone. One that is no longer plugged in is forgotten and the default
 * opens instead, so a missing headset never blocks dictation; `fellBack` says it happened.
 */
export async function openMicrophone(
  id: string
): Promise<{ media: MediaStream; fellBack: boolean }> {
  try {
    return {
      media: await navigator.mediaDevices.getUserMedia({ audio: constraints(id) }),
      fellBack: false,
    };
  } catch (error) {
    if (id === "" || !gone(error)) throw error;
    saveMicrophoneId("");
    return {
      media: await navigator.mediaDevices.getUserMedia({ audio: constraints("") }),
      fellBack: true,
    };
  }
}

export function stopTracks(media: MediaStream): void {
  for (const track of media.getTracks()) track.stop();
}

/** The name the system gives the microphone `media` records from; empty when unknown. */
export function microphoneName(media: MediaStream | null): string {
  return media?.getTracks()[0]?.label ?? "";
}

/** The microphones this browser can record from, the system default first. */
export async function listMicrophones(): Promise<MicrophoneOption[]> {
  const devices = navigator.mediaDevices as Partial<MediaDevices> | undefined;
  if (devices?.enumerateDevices === undefined) return [];
  const inputs = (await devices.enumerateDevices()).filter(
    device => device.kind === "audioinput" && device.deviceId !== "default"
  );
  return [
    { id: "", label: m.composer_states_system_default({}, { locale: getLocale() }) },
    ...inputs.map((device, index) => ({
      id: device.deviceId,
      label:
        device.label ||
        m.composer_states_microphone_value({ value: index + 1 }, { locale: getLocale() }),
    })),
  ];
}
