// Invariant: dictation records from the microphone the operator chose in this browser; a chosen
// microphone that is gone falls back to the default and is forgotten instead of blocking dictation.
// Owning layer: the microphone helpers behind the composer dictation hook.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  listMicrophones,
  MICROPHONE_STORAGE_KEY,
  openMicrophone,
  savedMicrophoneId,
  saveMicrophoneId,
} from "../voice-microphone";

const media = { getTracks: () => [] } as unknown as MediaStream;

function stubDevices(devices: Partial<MediaDevices>) {
  Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: devices });
}

describe("voice microphone", () => {
  beforeEach(() => window.localStorage.removeItem(MICROPHONE_STORAGE_KEY));
  afterEach(() => Reflect.deleteProperty(navigator, "mediaDevices"));

  it("Should open the remembered microphone by its exact device id", async () => {
    const getUserMedia = vi.fn(async () => media);
    stubDevices({ getUserMedia });
    saveMicrophoneId("headset");

    const opened = await openMicrophone(savedMicrophoneId());
    expect(opened.fellBack).toBe(false);
    expect(getUserMedia).toHaveBeenCalledWith({
      audio: { echoCancellation: true, noiseSuppression: true, deviceId: { exact: "headset" } },
    });
  });

  it("Should fall back to the default and forget a microphone that is gone", async () => {
    const getUserMedia = vi.fn(async (constraints?: MediaStreamConstraints) => {
      const audio = constraints?.audio as MediaTrackConstraints;
      if (audio.deviceId !== undefined) throw new DOMException("gone", "OverconstrainedError");
      return media;
    });
    stubDevices({ getUserMedia });
    saveMicrophoneId("unplugged");

    const opened = await openMicrophone("unplugged");
    expect(opened).toEqual({ media, fellBack: true });
    expect(savedMicrophoneId()).toBe("");
  });

  it("Should not hide a refused permission behind the fallback", async () => {
    const getUserMedia = vi.fn(async () => {
      throw new DOMException("denied", "NotAllowedError");
    });
    stubDevices({ getUserMedia });
    saveMicrophoneId("headset");

    await expect(openMicrophone("headset")).rejects.toThrow("denied");
    // A retry with the default would get the same refusal and would forget a working choice.
    expect(getUserMedia).toHaveBeenCalledTimes(1);
    expect(savedMicrophoneId()).toBe("headset");
  });

  it("Should list the system default first and every other input by name", async () => {
    stubDevices({
      enumerateDevices: vi.fn(async () => [
        { kind: "audioinput", deviceId: "default", label: "Default - Headset" },
        { kind: "audioinput", deviceId: "headset", label: "Headset Microphone" },
        { kind: "videoinput", deviceId: "camera", label: "Webcam" },
        { kind: "audioinput", deviceId: "unnamed", label: "" },
      ]) as unknown as MediaDevices["enumerateDevices"],
    });
    expect(await listMicrophones()).toEqual([
      { id: "", label: "System default" },
      { id: "headset", label: "Headset Microphone" },
      { id: "unnamed", label: "Microphone 2" },
    ]);
  });
});
