import { createContext, runInContext } from "node:vm";
import type { ExecutionScript, WebSource } from "electron";
import { expect, it, vi } from "vitest";

import { restorePrompt } from "../page-prompt";

/** The page world after the change of Electron, and the worlds that keep the native function. */
function pageWorld(answer: string | null) {
  const native = { prompt: vi.fn((_message: string, _value: string) => answer) };
  const document = new EventTarget();
  const page = createContext({ document });
  runInContext(
    `globalThis.window = globalThis;
     window.prompt = () => { throw new Error("prompt() is not supported."); };`,
    page
  );
  const nativeWorld = createContext(native);
  restorePrompt(
    {
      // Electron sends the source text of the function, so its closure is lost.
      executeInMainWorld: ({ func, args = [] }: ExecutionScript) =>
        runInContext(`(${func.toString()})`, page)(...args),
    },
    {
      executeJavaScriptInIsolatedWorld: (
        world: number,
        [script]: WebSource[],
        _gesture?: boolean,
        done?: (result: unknown, error: Error) => void
      ) => {
        const changed = world === 0 || world === 999;
        const result: unknown = runInContext(script?.code ?? "", changed ? page : nativeWorld);
        done?.(result, new Error("Electron gives no error here."));
        return Promise.resolve(result);
      },
    }
  );
  /** The load of an element, which Chromium reports to the capture listeners of the document. */
  const loaded = (element: object) => {
    const event = new Event("load");
    Object.defineProperty(event, "target", { value: element });
    document.dispatchEvent(event);
  };
  return { native, loaded, run: (code: string): unknown => runInContext(code, page) };
}

it.each([
  { call: `prompt("Name", "Draft 1")`, asked: ["Name", "Draft 1"], answer: "Groceries" },
  { call: `prompt("Name", "Draft 1")`, asked: ["Name", "Draft 1"], answer: "" },
  { call: `prompt("Name")`, asked: ["Name", ""], answer: null },
  { call: `prompt(null, 7)`, asked: ["null", "7"], answer: "8" },
  { call: String.raw`prompt("\"); alert(\"1\n")`, asked: [`"); alert("1\n`, ""], answer: "a" },
])("asks the native prompt for $call and returns $answer", ({ call, asked, answer }) => {
  const { native, run } = pageWorld(answer);
  expect(run(call)).toBe(answer);
  expect(native.prompt).toHaveBeenCalledExactlyOnceWith(...asked);
});

it("gives its prompt to a loaded frame that has only the one of Electron", () => {
  const { native, loaded } = pageWorld("Groceries");
  // Electron gives its function this name, so V8 gives it this source text.
  const electron = { toString: () => "function prompt() { [native code] }" };
  const frame: { prompt: (message?: string) => unknown } = {
    prompt: Object.assign(() => undefined, electron),
  };
  loaded({ contentWindow: frame });
  expect(frame.prompt("Name")).toBe("Groceries");
  expect(native.prompt).toHaveBeenCalledExactlyOnceWith("Name", "");

  const custom = () => "own";
  for (const prompt of [custom, custom.bind(null)]) {
    const other = { prompt };
    loaded({ contentWindow: other });
    expect(other.prompt).toBe(prompt);
  }

  // An error of a listener is an uncaught error, which fails the run.
  loaded({});
  loaded({
    get contentWindow(): never {
      throw new Error("Blocked a frame with another origin.");
    },
  });
});
