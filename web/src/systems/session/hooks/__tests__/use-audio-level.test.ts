// Invariant: the recording meter is decoration. A browser that refuses the audio graph leaves the
// meter flat, releases what it opened and starts no sampling; the recording does not depend on it.
// Owning layer: the meter hook behind the composer dictation control.
import { renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AUDIO_LEVEL_BARS, useAudioLevel } from "../use-audio-level";

const stream = { getTracks: () => [] } as unknown as MediaStream;
const silent = Array.from({ length: AUDIO_LEVEL_BARS }, () => 0);

describe("useAudioLevel", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("Should stay flat when the browser refuses an audio context", () => {
    vi.stubGlobal(
      "AudioContext",
      vi.fn(function () {
        throw new DOMException("too many contexts", "NotSupportedError");
      })
    );
    const setInterval = vi.spyOn(window, "setInterval");
    const { result } = renderHook(() => useAudioLevel(stream));
    expect(result.current).toEqual(silent);
    expect(setInterval).not.toHaveBeenCalled();
  });

  it("Should close the context when the stream cannot feed the meter", () => {
    const close = vi.fn(async () => undefined);
    vi.stubGlobal(
      "AudioContext",
      vi.fn(function () {
        return {
          close,
          createMediaStreamSource: () => {
            throw new DOMException("no audio track", "InvalidStateError");
          },
        };
      })
    );
    const setInterval = vi.spyOn(window, "setInterval");
    const { result } = renderHook(() => useAudioLevel(stream));
    expect(result.current).toEqual(silent);
    expect(close).toHaveBeenCalledTimes(1);
    expect(setInterval).not.toHaveBeenCalled();
  });
});
