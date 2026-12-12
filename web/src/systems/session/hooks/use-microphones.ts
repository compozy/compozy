import { useCallback, useEffect, useState } from "react";

import type { MicrophoneSwitchResult } from "../lib/voice-dictation-types";
import { listMicrophones, type MicrophoneOption, savedMicrophoneId } from "../lib/voice-microphone";

export interface Microphones {
  options: readonly MicrophoneOption[];
  /** The remembered choice; "" follows the system default. */
  selectedId: string;
  select: (id: string) => void;
}

/** The microphones to offer while recording, refreshed when a device is plugged in or removed. */
export function useMicrophones(
  active: boolean,
  switchTo: (id: string) => Promise<MicrophoneSwitchResult>
): Microphones {
  const [options, setOptions] = useState<MicrophoneOption[]>([]);
  const [selectedId, setSelectedId] = useState(savedMicrophoneId);

  useEffect(() => {
    if (!active) return;
    let current = true;
    const refresh = () => {
      void listMicrophones()
        .then(list => {
          if (!current) return;
          setOptions(list);
          // A missing device falls back to the default and forgets the choice; show that.
          setSelectedId(savedMicrophoneId());
        })
        .catch((error: unknown) => console.warn("Failed to list microphones", error));
    };
    refresh();
    const devices = navigator.mediaDevices as Partial<MediaDevices> | undefined;
    devices?.addEventListener?.("devicechange", refresh);
    return () => {
      current = false;
      devices?.removeEventListener?.("devicechange", refresh);
    };
  }, [active]);

  const select = useCallback(
    (id: string) => {
      const previous = selectedId;
      setSelectedId(id);
      // Show the microphone that records now: the default after a fallback, the old one on failure.
      void switchTo(id).then(applied => {
        if (applied === undefined) return;
        setSelectedId(applied ?? previous);
      });
    },
    [selectedId, switchTo]
  );
  return { options, selectedId, select };
}
