import type { ContextBridge, WebFrame } from "electron";

/** Electron changes the page world (0) and the preload world (999), and no other world. */
const nativeWorld = 1000;

/**
 * Gives each page `window.prompt` again. Electron replaces it with a function that throws. This
 * function calls the one of Chromium in a world that Electron does not change, so the page waits
 * for the dialog and the debugger reports it, as for `confirm`.
 *
 * The preload script does this in each frame, but it does not run in a frame that a script read
 * before the frame loaded. Chromium then keeps the window of the empty document for a frame of the
 * same origin, and Electron starts the preload only in a new one. Such a frame gets the function of
 * its parent, which shows the same origin.
 */
export function restorePrompt(
  bridge: Pick<ContextBridge, "executeInMainWorld">,
  frame: Pick<WebFrame, "executeJavaScriptInIsolatedWorld">
): void {
  const ask = (message: string, value: string): string | null => {
    let answer: string | null = null;
    const code = `prompt(${JSON.stringify(message)}, ${JSON.stringify(value)})`;
    // Electron runs the script and the callback before it returns.
    void frame.executeJavaScriptInIsolatedWorld(nativeWorld, [{ code }], false, result => {
      if (typeof result === "string") answer = result;
    });
    return answer;
  };
  bridge.executeInMainWorld({
    // Electron sends the source text of this function to the page world. It can use its arguments
    // only. The page can change `String`, but it cannot change a template literal.
    func: (native: typeof ask) => {
      const page = {
        prompt(message: unknown = "", value: unknown = "") {
          return native(`${message}`, `${value}`);
        },
      };
      window.prompt = page.prompt;
      const restoreFrame = ({ target }: Event) => {
        try {
          const frame = (target as HTMLIFrameElement).contentWindow;
          // A frame with its own preload script, or a page with its own function, keeps it. The text
          // of a bound function also has the native mark, but it never has a name.
          if (frame && `${frame.prompt}`.startsWith("function prompt() { [native code]"))
            frame.prompt = page.prompt;
        } catch {
          // Chromium refuses the window of another origin. That frame has its own preload script.
        }
      };
      document.addEventListener("load", restoreFrame, { capture: true });
    },
    args: [ask],
  });
}
