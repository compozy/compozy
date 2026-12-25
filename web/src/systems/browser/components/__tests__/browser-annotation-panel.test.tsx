import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { Button } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createDeferred } from "@/test/event-recorder";
import { browserApi } from "../../adapters/browser-api";
import { useBrowserWindow } from "../../hooks/use-browser-window";
import { browserMarks } from "../../lib/browser-annotations";
import { pendingBrowserAnnotationsStore as drafts } from "../../stores/pending-browser-annotations-store";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import type { BrowserTab, BrowserWindowAppProps } from "../../types";
import { BrowserAnnotationPanel } from "../browser-annotation-panel";
import { DesktopWindowLayer } from "../desktop-layers";

const endDictation = vi.hoisted(() => vi.fn());
vi.mock("../../hooks/use-browser-dictation", () => ({
  useBrowserDictation: () => {
    useEffect(() => () => endDictation(), []);
    return { engine: { kind: "none" }, dictation: { phase: "idle" } };
  },
}));
const scope = { workspaceId: "test", computerId: "runner" };
const tab = browserTabFixture({
  browser_profile: "default",
  control: {
    annotating: false,
    devtools: false,
    draining: false,
    owner: "human:operator",
    epoch: 1,
  },
  pending_dialog: null,
  pending_file_choosers: [],
  runtime: "headless",
  tab_id: "tab",
  title: "Shop",
  url: "https://shop.example",
  vault_tainted: false,
  viewport: { mode: "fill", width: 900, height: 600 },
});
const annotation = {
  id: "annotation",
  kind: "browser-annotation",
  comment: "Check contrast",
  page_title: tab.title,
  page_url: tab.url,
  tab_id: tab.tab_id,
  target_summary: "Pay",
};
function Editor({ app, current }: { app: BrowserWindowAppProps; current: BrowserTab }) {
  const { editor, chrome } = useBrowserWindow(app, current);
  if (!editor.session)
    return (
      <Button type="button" onClick={() => chrome.more("annotate")}>
        Start
      </Button>
    );
  return (
    <>
      <Button type="button" onClick={() => editor.select({ point: { x: 5, y: 4 } })}>
        Pick
      </Button>
      <BrowserAnnotationPanel editor={editor} />
    </>
  );
}
function setup(failSend = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onOpenSession = vi.fn();
  const onSendAnnotation = vi.fn().mockImplementation(async () => {
    if (failSend) throw new Error("Unavailable");
  });
  const app: BrowserWindowAppProps = {
    ...scope,
    mode: "tab",
    tabId: "tab",
    onOpenTab: vi.fn(),
    onOpenJournal: vi.fn(),
    onOpenSettings: vi.fn(),
    onOpenSession,
    onOpenVault: vi.fn(),
    onSendAnnotation,
    sessions: [
      { id: "first", title: "First" },
      { id: "second", title: "Second" },
    ],
  };
  vi.spyOn(browserApi, "startAnnotation").mockResolvedValue({
    annotation_session_id: "edit",
    document_seq: 42,
    expires_at: new Date(Date.now() + 60000).toISOString(),
    tab_id: "tab",
  });
  vi.spyOn(browserApi, "pick").mockResolvedValue({
    element: {
      target_id: "button",
      selector: "button",
      name: "Pay",
      tag_name: "button",
      summary: "Pay",
      role: "button",
      styles: "color: black",
      html_preview: "",
    },
    quads: [[0, 0, 10, 0, 10, 8, 0, 8]],
  });
  const cancel = vi.spyOn(browserApi, "cancelAnnotation").mockResolvedValue({ ok: true });
  const preview = vi.spyOn(browserApi, "previewStyle").mockResolvedValue({ ok: true });
  const commit = vi.spyOn(browserApi, "commitAnnotation").mockResolvedValue(annotation);
  return { app, client, onOpenSession, onSendAnnotation, cancel, preview, commit };
}
async function panel(incognito = false, failSend = false) {
  const { app, client, onOpenSession, onSendAnnotation, cancel, preview, commit } = setup(failSend);
  const { unmount } = render(
    <QueryClientProvider client={client}>
      <Editor app={app} current={incognito ? { ...tab, browser_profile: "incognito" } : tab} />
    </QueryClientProvider>
  );
  await userEvent.click(screen.getByRole("button", { name: "Start" }));
  await userEvent.click(await screen.findByRole("button", { name: "Pick" }));
  await screen.findByText("Pay");
  return { onOpenSession, onSendAnnotation, cancel, preview, commit, unmount };
}
afterEach(() => {
  vi.useRealTimers();
  drafts.clear("first", scope);
  drafts.clear("second", scope);
  vi.restoreAllMocks();
});
describe("BrowserAnnotationPanel", () => {
  it("retains the tab owner and ignores unresolved annotation destinations", () => {
    for (const workspaceId of ["", "global", "ws_a", "@user"]) {
      const owner = { ...scope, workspaceId };
      drafts.add({ ...owner, targetSessionId: "first", annotation });
      expect(drafts.get("first", owner).map(item => item.workspaceId)).toEqual(
        workspaceId === "ws_a" || workspaceId === "@user" ? [workspaceId] : []
      );
      drafts.clear("first", owner);
    }
  });
  it("finishes the current resize and locks the viewport before annotation starts", async () => {
    const { app, client } = setup();
    const resizing = createDeferred<Awaited<ReturnType<typeof browserApi.resize>>>();
    vi.spyOn(browserApi, "resize").mockReturnValue(resizing.promise);
    const onAnnotationPanelChange = vi.fn();
    const { result } = renderHook(
      () => useBrowserWindow({ ...app, onAnnotationPanelChange }, tab),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    act(() => result.current.resize.mutate(tab.viewport));
    await waitFor(() => expect(browserApi.resize).toHaveBeenCalledOnce());
    act(() => result.current.chrome.more("annotate"));
    await waitFor(() => expect(result.current.editor.busy).toBe(true));
    expect(result.current.locked).toBe(true);
    expect(browserApi.startAnnotation).not.toHaveBeenCalled();
    expect(onAnnotationPanelChange).not.toHaveBeenCalled();
    resizing.resolve({
      tab_id: tab.tab_id,
      action: "resize",
      url: tab.url,
      title: tab.title,
      ok: true,
      epoch: 1,
    });
    await waitFor(() => expect(result.current.editor.session?.annotation_session_id).toBe("edit"));
    expect(onAnnotationPanelChange).toHaveBeenCalledExactlyOnceWith(tab.tab_id);
    act(() => result.current.editor.cancel());
    await waitFor(() => expect(result.current.locked).toBe(false));
    expect(onAnnotationPanelChange).toHaveBeenLastCalledWith(undefined);
  });

  it("toggles only the addressed tab from the command palette and detaches on close", async () => {
    const { cancel, unmount } = await panel();
    const toggle = (tabId: string) =>
      fireEvent(window, new CustomEvent("compozy:browser-annotate", { detail: { tabId } }));
    toggle("other");
    expect(cancel).not.toHaveBeenCalled();
    toggle(tab.tab_id);
    await screen.findByRole("button", { name: "Start" });
    expect(cancel).toHaveBeenCalledOnce();
    toggle(tab.tab_id);
    await screen.findByRole("button", { name: "Pick" });
    expect(browserApi.startAnnotation).toHaveBeenCalledTimes(2);
    unmount();
    toggle(tab.tab_id);
    expect(browserApi.startAnnotation).toHaveBeenCalledTimes(2);
  });
  it("commits the daemon target and queues one chip only for the selected session", async () => {
    const { commit, onOpenSession, onSendAnnotation } = await panel();
    await userEvent.click(screen.getByLabelText("Target session"));
    await userEvent.click(await screen.findByRole("option", { name: "Second" }));
    await userEvent.type(screen.getByLabelText("Comment"), "Check contrast");
    await userEvent.click(screen.getByRole("button", { name: "Attach to session" }));
    await waitFor(() => expect(onOpenSession).toHaveBeenCalledWith("second"));
    expect(commit).toHaveBeenCalledWith(
      expect.objectContaining(scope),
      "tab",
      "edit",
      expect.objectContaining({
        session_id: "second",
        target_ids: ["button"],
        document_seq: 42,
        comment: "Check contrast",
      })
    );
    expect(drafts.get("first", scope)).toHaveLength(0);
    expect(drafts.get("second", { ...scope, computerId: "local" })).toHaveLength(0);
    expect(drafts.get("second", scope)[0]?.annotation).toEqual(annotation);
    expect(onSendAnnotation).not.toHaveBeenCalled();
  });
  it("previews an allowed style on the selected element and rolls it back on close", async () => {
    const { preview, cancel, unmount } = await panel();
    await userEvent.click(screen.getByRole("button", { name: "Live styles" }));
    const color = screen.getByLabelText("Text color");
    fireEvent.change(color, { target: { value: "#334455" } });
    fireEvent.blur(color);
    await waitFor(() =>
      expect(preview).toHaveBeenCalledWith(expect.objectContaining(scope), "tab", "edit", {
        target_id: "button",
        property: "color",
        value: "#334455",
        document_seq: 42,
      })
    );
    unmount();
    expect(cancel).toHaveBeenCalledWith(expect.objectContaining(scope), "tab", "edit");
  });
  it("cancels a style preview with Escape after Enter applies a field", async () => {
    const { cancel } = await panel();
    await userEvent.click(screen.getByRole("button", { name: "Live styles" }));
    await userEvent.type(screen.getByLabelText("Text color"), "#ff3366{Enter}");
    const reset = await screen.findByRole("button", { name: "Reset Text color" });
    await waitFor(() => expect(reset).toBeEnabled());
    const tools = screen.getByRole("complementary", { name: "Annotation tools" });
    expect(tools).toHaveFocus();
    // Safari marks the Escape of an input method only with key code 229.
    expect(fireEvent.keyDown(tools, { key: "Escape", keyCode: 229 })).toBe(true);
    await userEvent.keyboard("{Escape}");
    await screen.findByRole("button", { name: "Start" });
    expect(cancel).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), "tab", "edit");
  });

  it("requires explicit persistence confirmation for a private image", async () => {
    const { commit } = await panel(true);
    const attach = screen.getByRole("button", { name: "Attach to session" });
    expect(attach).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox"));
    await userEvent.click(attach);
    await waitFor(() =>
      expect(commit).toHaveBeenCalledWith(
        expect.anything(),
        "tab",
        "edit",
        expect.objectContaining({ confirm_incognito: true })
      )
    );
  });
  it.each([true, false])(
    "retains the chip until session acceptance, failed handoff = %s",
    async failed => {
      const { onOpenSession, onSendAnnotation } = await panel(false, failed);
      await userEvent.click(screen.getByRole("button", { name: "Send" }));
      await waitFor(() => expect(onSendAnnotation).toHaveBeenCalledOnce());
      expect(onSendAnnotation).toHaveBeenCalledWith(
        expect.objectContaining({ annotation, targetSessionId: "first" })
      );
      if (failed) await waitFor(() => expect(onOpenSession).toHaveBeenCalledWith("first"));
      else expect(onOpenSession).not.toHaveBeenCalled();
      expect(drafts.get("first", scope)).toHaveLength(1);
    }
  );
  it("splits long strokes without dropping the shared endpoint", () => {
    const points = Array.from({ length: 207 }, (_, x) => ({ x, y: 2 }));
    const marks = browserMarks([{ id: "one", points, region: false }]);
    expect(marks.Strokes.map(s => s.Segments.length)).toEqual([100, 100, 6]);
    expect(marks.Strokes[1]?.Start).toEqual(marks.Strokes[0]?.Segments.at(-1)?.End);
  });
});

it("keeps a renewed session until its own end event and preserves the unsent comment", async () => {
  vi.useFakeTimers();
  const { app, client, cancel } = setup();
  const { result } = renderHook(() => useBrowserWindow(app, tab), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  await act(async () => {
    result.current.editor.start();
    await vi.advanceTimersByTimeAsync(50000);
  });
  await act(async () => {
    result.current.editor.select({ point: { x: 5, y: 4 } });
    await vi.advanceTimersByTimeAsync(15000);
  });
  act(() => result.current.editor.setComment("Review the total"));
  act(() => {
    result.current.pageEvents.annotationEnded("old-session", 42);
    result.current.pageEvents.annotationEnded("edit", 41);
  });
  expect(result.current.editor.targets).toHaveLength(1);
  expect(result.current.locked).toBe(true);
  act(() => result.current.pageEvents.annotationEnded("edit", 42));
  expect(result.current.editor.session).toBeUndefined();
  expect(result.current.editor.comment).toBe("Review the total");
  expect(result.current.editor.targets).toEqual([]);
  expect(result.current.locked).toBe(false);
  expect(cancel).not.toHaveBeenCalled();
});

it("cancels the active annotation before discarding a stale selection", async () => {
  const { app, client, cancel } = setup();
  const pending = createDeferred<Awaited<ReturnType<typeof browserApi.cancelAnnotation>>>();
  cancel.mockReturnValueOnce(pending.promise);
  const { result, rerender } = renderHook((current: BrowserTab) => useBrowserWindow(app, current), {
    initialProps: tab,
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  act(() => result.current.editor.start());
  await waitFor(() => expect(result.current.editor.session).toBeDefined());
  act(() => result.current.editor.setComment("Review the total"));
  rerender({ ...tab, control: { ...tab.control, annotating: true } });
  rerender({ ...tab, control: { ...tab.control, annotating: false } });
  await waitFor(() =>
    expect(cancel).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(scope), "tab", "edit")
  );
  expect(result.current.editor.session).toBeDefined();
  pending.resolve({ ok: true });
  await waitFor(() => expect(result.current.editor.session).toBeUndefined());
  expect(result.current.editor.comment).toBe("Review the total");
  expect(result.current.editor.targets).toEqual([]);
  expect(result.current.locked).toBe(false);
});
it("offers session creation without presenting an unsent attachment as Send", async () => {
  const { app, client } = setup();
  const create = vi.fn();
  const empty = { ...app, sessions: [], onSendAnnotation: undefined, onCreateSession: create };
  render(
    <QueryClientProvider client={client}>
      <Editor app={empty} current={tab} />
    </QueryClientProvider>
  );
  await userEvent.click(screen.getByRole("button", { name: "Start" }));
  await userEvent.click(await screen.findByRole("button", { name: "Start session" }));
  expect(create).toHaveBeenCalledOnce();
  expect(screen.queryByRole("button", { name: "Send" })).toBeNull();
});

it("puts the tools of a narrow window above a native page, and beside it in a wide window", async () => {
  const watched = new Set<() => void>();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      changed: () => void;
      constructor(changed: () => void) {
        this.changed = changed;
      }
      observe() {
        watched.add(this.changed);
      }
      unobserve() {}
      disconnect() {
        watched.delete(this.changed);
      }
    }
  );
  // jsdom has no container query. The probe of the panel is one pixel wide in a narrow window.
  let width = 1;
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(
    () => new DOMRect(0, 0, width, 10)
  );
  const resize = (next: number) =>
    act(() => {
      width = next;
      for (const changed of watched) changed();
    });
  const { app, client } = setup();
  const { unmount } = render(
    <QueryClientProvider client={client}>
      <DesktopWindowLayer nativeTabId={tab.tab_id}>
        <Editor app={app} current={tab} />
      </DesktopWindowLayer>
    </QueryClientProvider>
  );
  const layer = () =>
    screen
      .getByRole("complementary", { name: "Annotation tools" })
      .closest(`[data-browser-layer="${tab.tab_id}"]`);
  try {
    await userEvent.click(screen.getByRole("button", { name: "Start" }));
    await userEvent.click(await screen.findByRole("button", { name: "Pick" }));
    await screen.findByText("Pay");
    expect(layer()).not.toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Live styles" }));
    await userEvent.type(screen.getByLabelText("Comment"), "Check contrast");
    endDictation.mockClear();
    for (const [next, above] of [
      [16, false],
      [1, true],
    ] as const) {
      resize(next);
      expect(layer() !== null).toBe(above);
      expect(screen.getByLabelText("Comment")).toHaveValue("Check contrast");
      expect(screen.getByLabelText("Comment")).toHaveFocus();
      expect(screen.getByLabelText("Text color")).toBeInTheDocument();
    }
    expect(endDictation).not.toHaveBeenCalled();
  } finally {
    unmount();
    vi.unstubAllGlobals();
  }
});

it("Should keep an annotation draft and the target session across language changes", async () => {
  const previous = getLocalePreference();
  try {
    const { cancel, commit } = await panel();
    const comment = screen.getByPlaceholderText("Describe the change");
    fireEvent.change(comment, { target: { value: "Keep this text" } });
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(screen.getByPlaceholderText("Descreva a alteração")).toBe(comment);
    expect(comment).toHaveValue("Keep this text");
    expect(screen.getByLabelText("Sessão de destino")).toHaveTextContent("First");
    expect(cancel).not.toHaveBeenCalled();
    expect(commit).not.toHaveBeenCalled();
  } finally {
    act(() => {
      setLocalePreference(previous);
    });
  }
});
