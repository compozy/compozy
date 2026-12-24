// AltGr arrives as Control and Alt together.
export function altGraph(input: Electron.Input): boolean {
  return input.control && input.alt && !input.meta && input.key.length === 1;
}

// A held key needs its own `char` event, because Electron does not derive one on replay.
function sendsCharacter(input: Electron.Input): boolean {
  // On macOS, Control and Option together are a shortcut and insert no text.
  if (altGraph(input)) return process.platform !== "darwin";
  return input.key.length === 1 && !input.control && !input.meta;
}

/** The events that give a stopped key to a page or to the shell. */
export function replayKey(input: Electron.Input): Electron.KeyboardInputEvent[] {
  if (input.type !== "keyDown" && input.type !== "keyUp") return [];
  const modifiers: NonNullable<Electron.KeyboardInputEvent["modifiers"]> = [];
  if (input.control) modifiers.push("control");
  if (input.alt) modifiers.push("alt");
  if (input.meta) modifiers.push("meta");
  if (input.shift) modifiers.push("shift");
  const events: Electron.KeyboardInputEvent[] = [
    { type: input.type, keyCode: input.key, modifiers },
  ];
  if (input.type === "keyDown" && sendsCharacter(input))
    events.push({ type: "char", keyCode: input.key, modifiers });
  return events;
}
