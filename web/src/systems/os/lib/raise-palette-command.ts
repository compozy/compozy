type PaletteCommandListener = (commandId: string) => void;

const listeners = new Set<PaletteCommandListener>();

/**
 * Lets a window run a palette command through the shell's one dispatch.
 *
 * A page of the Browser gets some chords before the shell. When it does not use one, its window
 * publishes the command here, and the shell runs it as if the chord came from its own listener.
 */
export function subscribePaletteCommands(listener: PaletteCommandListener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function raisePaletteCommand(commandId: string): void {
  for (const listener of listeners) listener(commandId);
}
