import { zoomTerminal } from "./terminal-appearance";
import { isApplePlatform, terminalKeyAction, terminalReleasesKey } from "./terminal-key-policy";
import { clearTerminalScrollback, type TerminalInstance } from "./terminal-registry";

const SHELL_INPUT = {
  begin: "\x01",
  end: "\x05",
  "word-left": "\x1bb",
  "word-right": "\x1bf",
  "delete-word": "\x17",
  "delete-line": "\x15",
};

export function bindTerminalKeyboard(instance: TerminalInstance) {
  const { terminal } = instance;
  const apple = isApplePlatform(typeof navigator === "undefined" ? "" : navigator.platform);
  terminal.attachCustomKeyEventHandler(event => {
    const shell =
      terminal.buffer.active.type === "normal" &&
      terminal.modes.mouseTrackingMode === "none" &&
      !terminal.modes.applicationCursorKeysMode;
    const action = terminalKeyAction(event, apple, shell);
    if (!action || (action === "newline" && !terminal.modes.bracketedPasteMode)) {
      return !terminalReleasesKey(event, {
        hasSelection: terminal.getSelection() !== "",
        apple,
        isHostShortcut: candidate =>
          Array.from(instance.listeners).some(listener => listener.isHostShortcut(candidate)),
      });
    }
    if (
      action.startsWith("zoom-") &&
      Array.from(instance.listeners).some(listener => listener.isHostShortcut(event))
    )
      return false;
    if (event.type !== "keydown") return false;
    event.preventDefault();
    event.stopPropagation();
    switch (action) {
      case "zoom-in":
      case "zoom-out":
      case "zoom-reset":
        zoomTerminal(instance, action === "zoom-in" ? 1 : action === "zoom-out" ? -1 : 0);
        break;
      case "page-up":
        terminal.scrollPages(-1);
        break;
      case "page-down":
        terminal.scrollPages(1);
        break;
      case "top":
        terminal.scrollToTop();
        break;
      case "bottom":
        terminal.scrollToBottom();
        break;
      case "select-all":
        terminal.selectAll();
        break;
      case "clear":
        clearTerminalScrollback(instance);
        break;
      case "newline":
        if (!terminal.options.disableStdin) terminal.paste("\n");
        break;
      default:
        if (!terminal.options.disableStdin) terminal.input(SHELL_INPUT[action], true);
    }
    return false;
  });
}
