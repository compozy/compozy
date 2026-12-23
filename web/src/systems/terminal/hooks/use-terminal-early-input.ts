import { useEffect, useEffectEvent, useRef, useState } from "react";

import { holdEarlyInput, NO_EARLY_INPUT } from "../lib/terminal-early-input";

export interface UseTerminalEarlyInputOptions {
  /** The connection accepts input now. */
  inputEnabled: boolean;
  /** The first connection is on its way and nothing forbids a hold. */
  canHold: boolean;
  send: (data: string) => void;
}

/**
 * Lets a person type before the terminal is connected.
 *
 * Only the first connection holds keys. A later drop keeps the keyboard shut, because the screen
 * a person answers can be gone by the time the stream returns.
 */
export function useTerminalEarlyInput({
  inputEnabled,
  canHold,
  send,
}: UseTerminalEarlyInputOptions): { holding: boolean; sendInput: (data: string) => void } {
  const held = useRef(NO_EARLY_INPUT);
  const [opened, setOpened] = useState(inputEnabled);
  if (inputEnabled && !opened) setOpened(true);
  const holding = canHold && !opened && !inputEnabled;

  function flush() {
    const { text } = held.current;
    held.current = NO_EARLY_INPUT;
    if (text) send(text);
  }
  const settle = useEffectEvent(() => {
    if (inputEnabled) flush();
    else held.current = NO_EARLY_INPUT;
  });
  useEffect(() => {
    if (!holding) settle();
  }, [holding]);

  return {
    holding,
    sendInput(data) {
      if (holding) {
        held.current = holdEarlyInput(held.current, data);
        return;
      }
      flush();
      send(data);
    },
  };
}
