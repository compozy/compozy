import { readFileSync } from "node:fs";
import { join } from "node:path";
import { toolMessageFromPart } from "@/components/assistant-ui/session-timeline-tool-message";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { createDeferred } from "@/test/event-recorder";
import { normalizeTranscriptEntries } from "../../lib/message-schemas";
import { expandTranscriptPatches } from "../../hooks/session-live-tail-helpers";
import { retainSessionToolDetails } from "../../lib/session-tool-details";
import { threadMessagesForTranscript } from "../../lib/session-thread-repository";
import { toTimelineParts } from "../../lib/timeline-message-parts";
import { sessionKeys } from "../../lib/query-keys";
import type { SessionTranscriptData } from "../../lib/session-transcript-query";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeAll, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { terminalInputRequestsQuery, type TerminalInputRequest } from "@/systems/terminal";
import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  DEV_SERVER_TERMINAL,
  SSH_STAGING_TERMINAL,
} from "@/systems/terminal/mocks/terminal-fixtures";
import { BrowserApiError, browserApi, type BrowserTab } from "@/systems/browser";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { terminalCatalogQuery, terminalScope, type TerminalInfo } from "@/systems/terminal/parts";

import { runtimeIdentityOptions } from "@/systems/status";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";
import {
  sessionDetailOptions,
  sessionInheritedTranscriptOptions,
  sessionTranscriptOptions,
} from "../../lib/query-options";
import { TranscriptDisclosuresProvider } from "../../contexts/transcript-disclosures-provider";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { stopTerminal } from "../../lib/session-terminal-stop";
import type { SessionPayload, UIMessage } from "../../types";
import { SessionTerminalInputList } from "../session-terminal-input-list";
import { SessionToolCallRow } from "../tool-call-card";

/** The catalog stream is a network boundary; a seeded cache must stay put. */
vi.mock("@/lib/ticketed-event-source", () => ({
  createStreamEventSource: () => ({
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    close: () => undefined,
    onmessage: null,
    onerror: null,
    onopen: null,
  }),
}));

/** The stop rules have their own suite (session-terminal.test.tsx). */
vi.mock("../../lib/session-terminal-stop", () => ({ stopTerminal: vi.fn() }));

const ARTIFACT_ID_A = `art_${"a".repeat(64)}`;
const ARTIFACT_ID_B = `art_${"b".repeat(64)}`;
const ARTIFACT_URI_A = `compozy://tool-artifacts/${ARTIFACT_ID_A}`;
const ARTIFACT_URI_B = `compozy://tool-artifacts/${ARTIFACT_ID_B}`;

function createQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
}

function stubBrowserImageURLs() {
  const createObjectURL = vi.fn(() => "blob:page");
  const revokeObjectURL = vi.fn();
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = createObjectURL;
      static revokeObjectURL = revokeObjectURL;
    }
  );
  return { createObjectURL, revokeObjectURL };
}

function encodedBytes(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return globalThis.btoa(binary);
}

function requestURL(input: RequestInfo | URL): URL {
  if (input instanceof Request) return new URL(input.url);
  return new URL(String(input), "http://localhost");
}

function truncatedMessage(uri = ARTIFACT_URI_A, preview = "bounded preview"): UIMessage {
  return makeToolMessage({
    toolName: "compozy__session_search",
    toolResult: {
      preview,
      truncated: true,
      artifacts: [
        {
          uri,
          name: "tool-result.json",
          mime_type: "application/vnd.compozy.tool-result+json",
          bytes: 256,
          sha256: uri.slice(-64),
        },
      ],
    },
  });
}

function artifactRow(workspaceId: string, message: UIMessage, queryClient = createQueryClient()) {
  return (
    <QueryClientProvider client={queryClient}>
      <SessionRuntimeRenderProvider sessionId="session-artifact-test" workspaceId={workspaceId}>
        <SessionToolCallRow message={message} defaultExpanded />
      </SessionRuntimeRenderProvider>
    </QueryClientProvider>
  );
}

function makeToolMessage(overrides: Partial<UIMessage> = {}): UIMessage {
  return {
    id: "tc-1",
    role: "tool_call",
    content: "",
    toolName: "Read",
    toolInput: { file_path: "/src/main.ts" },
    timestamp: Date.now(),
    ...overrides,
  };
}

const TERMINAL_ID = DEV_SERVER_TERMINAL.id;

function terminalMessage(
  envelope: Record<string, unknown>,
  input: Record<string, unknown> = { command: "bun run dev" },
  terminalId = TERMINAL_ID
): UIMessage {
  return makeToolMessage({
    role: "tool_result",
    toolName: "compozy__terminal_exec",
    toolInput: input,
    toolResult: { rawOutput: { terminal_id: terminalId, ...envelope } },
  });
}

/**
 * A terminal row inside its transcript: the workspace from the render context
 * and the profile from the session itself, with the catalog seeded for it.
 */
function terminalRow(
  message: UIMessage,
  options: {
    profileName?: string;
    catalog?: TerminalInfo[];
    requests?: TerminalInputRequest[];
    expanded?: boolean;
    shell?: OsShellHandle;
  } = {}
) {
  const client = createQueryClient();
  if (options.profileName) {
    client.setQueryData(sessionDetailOptions("ws-atlas", "sess-77ab").queryKey, {
      id: "sess-77ab",
      profile_name: options.profileName,
    } as unknown as SessionPayload);
    client.setQueryData(
      terminalCatalogQuery(terminalScope("ws-atlas", options.profileName)).queryKey,
      options.catalog ?? []
    );
    client.setQueryData(
      terminalInputRequestsQuery(terminalScope("ws-atlas", options.profileName)).queryKey,
      { pending: options.requests ?? [], resolved: [] }
    );
  }
  return (
    <QueryClientProvider client={client}>
      <OsShellContext value={options.shell ?? null}>
        <SessionRuntimeRenderProvider sessionId="sess-77ab" workspaceId="ws-atlas">
          <SessionToolCallRow message={message} defaultExpanded={options.expanded ?? true} />
        </SessionRuntimeRenderProvider>
      </OsShellContext>
    </QueryClientProvider>
  );
}

/** A desktop with no window yet. */
function terminalShell() {
  const userOpen = vi.fn().mockResolvedValue("w-terminal");
  const shell = {
    coordinator: { userOpen },
    projection: { get: () => ({ windows: {}, activeDesktopId: "desk" }) },
  } as unknown as OsShellHandle;
  return { shell, userOpen };
}

/** A terminal that the agent of this transcript opened. */
function ownedTerminal(terminal: TerminalInfo): TerminalInfo {
  return {
    ...terminal,
    owner: { session_id: "sess-77ab", home_session_id: "sess-77ab", opened_by: "agent" },
  };
}

function openedMessage(terminalId: string): UIMessage {
  return makeToolMessage({
    role: "tool_result",
    toolName: "compozy__terminal_open",
    toolInput: {},
    toolResult: { rawOutput: { terminal_id: terminalId } },
  });
}

function queryRoot(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tool-call-row"]');
}

function queryStatusIndicator(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tool-call-row-status"]');
}

function queryToolName(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tool-call-row-tool"]');
}

function queryPreview(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tool-call-row-preview"]');
}

function queryBody(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tool-call-row-body"]');
}

describe("Session SessionToolCallRow — wraps <SessionToolCallRow> from @compozy/ui", () => {
  beforeAll(async () => {
    // Warm lazy terminal modules once so the first supervised-terminal test
    // does not race RTL's default findBy timeout against cold Vite transforms.
    await Promise.all([import("../session-terminal-tool-row"), import("@/systems/terminal")]);
  });

  // This suite owns terminal-vs-tool rendering. Canvas drawing is browser I/O;
  // model an unavailable drawing context while retaining the real terminal block.
  beforeEach(() => {
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  // UT-027
  describe("browser steps", () => {
    const page = {
      tab_id: "brw_image",
      title: "Checkout",
      url: "http://localhost:3000/checkout",
    };
    const openTab = browserTabFixture({ ...page, home_session_id: "ses_build" });
    const closedTab = { ...openTab, state: "closed" as const, closed_at: "2026-12-22T04:00:00Z" };

    /** The daemon's two lists: the open tabs, and for each Browser the closed ones that can return. */
    function mockLists(open: BrowserTab[], closed: Record<string, BrowserTab[]> = {}) {
      return vi
        .spyOn(browserApi, "list")
        .mockImplementation(async (_scope, filters = {}) =>
          browserTabPageFixture(filters.closed ? closed[filters.session_id ?? ""] : open)
        );
    }
    const browserWindow = (tabId: string) =>
      expect.objectContaining({
        app: "browser",
        instanceKey: "ws-atlas:session:ses_build",
        route: {
          pathname: `/browser/${tabId}`,
          search: { workspace: "ws-atlas", session: "ses_build" },
        },
      });

    function renderStep(
      toolName: string,
      rawOutput: Record<string, unknown> = { structuredContent: page },
      toolInput: Record<string, unknown> = {},
      images?: NonNullable<UIMessage["toolResult"]>["images"]
    ) {
      const userOpen = vi.fn().mockResolvedValue("browser-window");
      const shell = {
        coordinator: { userOpen },
        projection: { get: () => ({ windows: {}, client: { workspaceId: "ws-atlas" } }) },
      } as unknown as OsShellHandle;
      const message = makeToolMessage({
        role: "tool_result",
        toolName,
        toolInput,
        toolResult: { rawOutput, images },
      });
      render(<OsShellContext value={shell}>{artifactRow("ws-atlas", message)}</OsShellContext>);
      return { userOpen };
    }

    it.each([
      ["compozy__browser_open", "Opened"],
      ["compozy__browser_navigate", "Opened"],
      ["compozy__browser_close", "Closed"],
      ["compozy__browser_reopen", "Reopened"],
    ])("names the page of %s after %s and links to it", async (toolName, verb) => {
      vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([openTab]));
      const { userOpen } = renderStep(toolName);
      expect(queryToolName()).toHaveTextContent(new RegExp(`^${verb}$`));
      expect(queryPreview()).toHaveTextContent("Checkout localhost:3000");
      fireEvent.click(await screen.findByRole("button", { name: "Show tab" }));
      await waitFor(() =>
        expect(userOpen).toHaveBeenCalledExactlyOnceWith(browserWindow("brw_image"))
      );
    });

    it("opens the page of a nested artifact in the Browser of its session", async () => {
      vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([openTab]));
      const { userOpen } = renderStep("compozy__browser_screenshot", {
        browser_artifact: { tab_id: "brw_image" },
      });
      fireEvent.click(await screen.findByRole("button", { name: "Show tab" }));
      await waitFor(() =>
        expect(userOpen).toHaveBeenCalledExactlyOnceWith(browserWindow("brw_image"))
      );
    });

    it("names the address when the page has no title", () => {
      vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([openTab]));
      renderStep(
        "compozy__browser_open",
        { tab_id: "brw_image" },
        { url: "https://ui.example.com/radio" }
      );
      expect(queryToolName()).toHaveTextContent(/^Opened$/);
      expect(queryPreview()).toHaveTextContent(/^ui\.example\.com\/radio$/);
    });

    it.each([
      ["the Browser of the session", "session-artifact-test"],
      ["the workspace Browser", ""],
    ])("reopens a closed tab of %s while the daemon keeps it", async (_name, home) => {
      mockLists([], { [home]: [closedTab] });
      const open = vi.spyOn(browserApi, "open");
      const reopen = vi.spyOn(browserApi, "reopenTab").mockResolvedValue({ ...openTab, life: 2 });
      const { userOpen } = renderStep("compozy__browser_navigate");
      fireEvent.click(await screen.findByRole("button", { name: "Reopen" }));
      await waitFor(() =>
        expect(userOpen).toHaveBeenCalledExactlyOnceWith(browserWindow("brw_image"))
      );
      expect(reopen).toHaveBeenCalledWith(
        expect.objectContaining({ workspaceId: "ws-atlas" }),
        "brw_image"
      );
      expect(open).not.toHaveBeenCalled();
    });

    it("offers the address when a tab passed its time before the click", async () => {
      const list = mockLists([], { "session-artifact-test": [closedTab] });
      vi.spyOn(browserApi, "reopenTab").mockImplementation(async () => {
        list.mockResolvedValue(browserTabPageFixture());
        throw new BrowserApiError("Too old", 409, "browser_tab_not_reopenable");
      });
      const { userOpen } = renderStep("compozy__browser_navigate");
      fireEvent.click(await screen.findByRole("button", { name: "Reopen" }));
      expect(await screen.findByRole("button", { name: "Open in new tab" })).toBeEnabled();
      expect(userOpen).not.toHaveBeenCalled();
    });

    it.each([
      ["call", { ephemeral: true }, page],
      ["result", {}, { ...page, browser_profile: "incognito" }],
      [
        "Codex call",
        {
          server: "compozy-hosted-tools",
          tool: "compozy__browser_open",
          arguments: { ephemeral: true },
        },
        { raw_output: { result: { structuredContent: page } } },
      ],
    ])(
      "links a private page of the %s only while its tab is open",
      async (_source, input, result) => {
        const list = mockLists([openTab]);
        renderStep("compozy__browser_open", result, input);
        expect(await screen.findByRole("button", { name: "Show tab" })).toBeVisible();
        cleanup();
        list.mockClear();
        mockLists([]);
        renderStep("compozy__browser_open", result, input);
        await waitFor(() => expect(screen.queryByRole("button", { name: "Show tab" })).toBeNull());
        expect(screen.queryByRole("button", { name: "Open in new tab" })).toBeNull();
        expect(list).toHaveBeenCalledExactlyOnceWith(
          expect.anything(),
          expect.not.objectContaining({ closed: true }),
          expect.anything()
        );
      }
    );

    it("opens the address of a tab that cannot return in the Browser of the session", async () => {
      mockLists([]);
      const open = vi
        .spyOn(browserApi, "open")
        .mockResolvedValue({ ...openTab, tab_id: "brw_again" });
      const { userOpen } = renderStep("compozy__browser_navigate");
      fireEvent.click(await screen.findByRole("button", { name: "Open in new tab" }));
      await waitFor(() =>
        expect(userOpen).toHaveBeenCalledExactlyOnceWith(browserWindow("brw_again"))
      );
      expect(open).toHaveBeenCalledWith(
        expect.objectContaining({ workspaceId: "ws-atlas" }),
        expect.objectContaining({ url: page.url, session_id: "session-artifact-test" })
      );
    });

    const capture = { ...page, artifact_id: "bart_ABC234" };
    const blocks = [
      { type: "text", text: "Captured." },
      { type: "text", text: JSON.stringify(capture) },
    ];
    it.each([
      ["another tool", "compozy__session_list", { result: { structuredContent: capture } }],
      ["metadata", "compozy__browser_open", { result: { metadata: capture } }],
      ["a padded ID", "compozy__browser_open", { result: { ...capture, tab_id: " brw_image" } }],
      [
        "excessive nesting",
        "compozy__browser_open",
        { result: { result: { result: { result: { result: { result: capture } } } } } },
      ],
    ] as const)("ignores a screenshot from %s", (_reason, name, value) => {
      const list = mockLists([openTab]);
      const thumbnail = vi.spyOn(browserApi, "thumbnail").mockResolvedValue(new Blob());
      renderStep(name, { raw_output: value });
      expect(list).not.toHaveBeenCalled();
      expect(thumbnail).not.toHaveBeenCalled();
    });

    it.each([
      ["a structured result", { structuredContent: capture }],
      ["a live result", { raw_output: capture }],
      [
        "Codex",
        {
          raw_output: {
            error: null,
            result: {
              structuredContent: capture,
              content: [{ type: "text", text: JSON.stringify({ ...page, title: "Ignored" }) }],
            },
          },
        },
      ],
      ["Codex text", { raw_output: { error: null, result: { content: blocks } } }],
      ["Claude JSON", { raw_output: JSON.stringify(capture) }],
      ["Claude text", { raw_output: blocks }],
    ] as const)(
      "opens the full screenshot from %s and releases both images",
      async (_source, result) => {
        const { createObjectURL, revokeObjectURL } = stubBrowserImageURLs();
        const thumbnail = new Blob(["small"], { type: "image/png" });
        const full = new Blob(["full"], { type: "image/png" });
        vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([openTab]));
        vi.spyOn(browserApi, "thumbnail").mockResolvedValue(thumbnail);
        const artifact = vi.spyOn(browserApi, "artifact").mockResolvedValue(full);
        renderStep("compozy__browser_save_screenshot", result);
        expect(queryPreview()).toHaveTextContent("Checkout localhost:3000");
        const trigger = await screen.findByRole("button", { name: "Open the image of Checkout" });
        expect(artifact).not.toHaveBeenCalled();
        fireEvent.click(trigger);
        expect(await screen.findByRole("img", { name: "Checkout" })).toHaveAttribute(
          "src",
          "blob:page"
        );
        expect(createObjectURL).toHaveBeenCalledWith(full);
        cleanup();
        expect(revokeObjectURL).toHaveBeenCalledTimes(createObjectURL.mock.calls.length);
      }
    );

    it("says that an image expired and offers a retry only for a failed read", async () => {
      vi.spyOn(browserApi, "list").mockResolvedValue(browserTabPageFixture([openTab]));
      const thumbnail = vi
        .spyOn(browserApi, "thumbnail")
        .mockRejectedValue(new BrowserApiError("Not found", 404, "browser_tab_not_found"));
      const screenshot = { ...page, artifact_id: "bart_ABC234" };
      renderStep("compozy__browser_save_screenshot", screenshot);
      expect(await screen.findByText("This image expired.")).toBeVisible();
      expect(screen.queryByRole("img")).toBeNull();
      expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();

      cleanup();
      thumbnail.mockRejectedValue(new BrowserApiError("Unavailable", 503, "browser_failed"));
      renderStep("compozy__browser_save_screenshot", screenshot);
      fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
      await waitFor(() => expect(thumbnail).toHaveBeenCalledTimes(3));
    });

    it("shows the image of the output only when the step has no stored page image", async () => {
      mockLists([openTab]);
      vi.spyOn(browserApi, "thumbnail").mockReturnValue(new Promise(() => undefined));
      const images = [{ mime: "image/png", bytes: 2048, digest: "c".repeat(64) }];
      const stored = { ...page, artifact_id: "bart_ABC234" };
      renderStep("compozy__browser_save_screenshot", stored, {}, images);
      expect(await screen.findByRole("status", { name: "Loading image" })).toBeVisible();
      expect(screen.queryByRole("list", { name: "Images" })).toBeNull();

      cleanup();
      renderStep("compozy__browser_save_screenshot", page, {}, images);
      expect(screen.getByRole("list", { name: "Images" })).toBeVisible();
    });
  });

  describe("images of the output", () => {
    const png = { mime: "image/png", bytes: 2048, digest: "a".repeat(64) };
    const heic = { mime: "image/heic", bytes: 512, digest: "b".repeat(64) };
    const imageMessage = makeToolMessage({
      role: "tool_result",
      toolName: "mcp__canvas__render",
      toolInput: { frame: "hero" },
      toolResult: {
        images: [png, heic],
        rawOutput: {
          content: [
            { type: "image", mimeType: png.mime },
            { type: "image", mimeType: heic.mime },
          ],
        },
      },
    });

    it("opens a lazy thumbnail of a fixed size in the image viewer", async () => {
      const user = userEvent.setup();
      const source = `/api/workspaces/ws-atlas/sessions/session-artifact-test/transcript/images/${png.digest}?tool_call_id=tc-1`;
      render(artifactRow("ws-atlas", imageMessage));
      expect(screen.getByRole("list", { name: "Images" }).children).toHaveLength(2);
      const trigger = screen.getByRole("button", { name: "Open image 1" });
      const thumbnail = trigger.querySelector("img");
      expect(thumbnail).toHaveAttribute("src", source);
      expect(thumbnail).toHaveAttribute("loading", "lazy");
      expect(thumbnail).toHaveAttribute("width", "176");
      expect(thumbnail).toHaveAttribute("height", "112");

      await user.click(trigger);
      expect(await screen.findByRole("img", { name: "Image 1" })).toHaveAttribute("src", source);
    });

    it("does not print the emptied image blocks as the result", () => {
      render(artifactRow("ws-atlas", imageMessage));
      expect(queryBody()).toHaveTextContent("hero");
      expect(queryBody()).not.toHaveTextContent("mimeType");
    });

    it("names the file that cannot show and reads it again on request", () => {
      render(artifactRow("ws-atlas", imageMessage));
      const broken = screen.getByRole("button", { name: "Open image 2" }).querySelector("img");
      if (!broken) throw new Error("the second thumbnail has no image");
      fireEvent.error(broken);
      expect(screen.getByText("Cannot show this image (image/heic, 512 B).")).toBeVisible();
      expect(screen.queryByRole("button", { name: "Open image 2" })).toBeNull();
      expect(screen.getByRole("button", { name: "Open image 1" })).toBeVisible();

      fireEvent.click(screen.getByRole("button", { name: "Retry" }));
      expect(screen.getByRole("button", { name: "Open image 2" })).toBeVisible();
    });
  });

  it("Should translate a live tool verb and preserve the command in the same row", () => {
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("en");
      });
      const command = "bun run build --filter=web";
      render(
        <SessionToolCallRow
          message={makeToolMessage({
            toolName: "Bash",
            toolInput: { command },
          })}
        />
      );
      const row = queryRoot();
      expect(queryToolName()).toHaveTextContent(/^Running$/);
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(queryRoot()).toBe(row);
      expect(queryToolName()).toHaveTextContent(/^Em execução$/);
      expect(queryPreview()?.textContent).toBe(command);
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should map Bash command summaries to the row preview slot", () => {
    const longCommand =
      "compozy tool invoke compozy__tool_info --input " + '{"tool_id":"compozy__skill_view"}';
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Bash",
          toolInput: { command: longCommand },
        })}
      />
    );
    expect(queryToolName()).toHaveTextContent(/^Running$/);
    const preview = queryPreview();
    expect(preview).not.toBeNull();
    expect(preview?.textContent).toContain("compozy tool invoke");
    expect(preview?.className).toContain("truncate");
  });

  it("Should show a hosted send's delivery once and keep its exact input behind Tool details", async () => {
    const user = userEvent.setup();
    const args = {
      session_id: "sess-peer",
      message: "Review the billing notes.",
      idempotency_key: "idem-send-1",
    };
    const message = makeToolMessage({
      toolName: "mcp.compozy-hosted-tools.compozy__session_prompt",
      toolInput: {
        server: "compozy-hosted-tools",
        tool: "compozy__session_prompt",
        arguments: args,
      },
    });
    const { rerender } = render(<SessionToolCallRow message={message} />);
    expect(queryToolName()).toHaveTextContent("Sending a message");
    expect(queryPreview()).toHaveTextContent(args.message);
    rerender(
      <SessionToolCallRow
        message={{
          ...message,
          role: "tool_result",
          toolResult: {
            rawOutput: {
              structuredContent: { prompt: { delivery: "held", reply_watch: { state: "armed" } } },
            },
          },
        }}
      />
    );
    expect(queryToolName()).toHaveTextContent("Sent a message");
    expect(queryPreview()).toHaveTextContent("Held until it resumes");
    await user.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    expect(queryBody()).toHaveTextContent("To sess-peer · Reply requested");
    expect(queryBody()).not.toHaveTextContent(args.idempotency_key);
    await user.click(screen.getByRole("button", { name: "Tool details" }));
    expect(queryBody()).toHaveTextContent(args.idempotency_key);
    expect(screen.getByRole("button", { name: "Copy tool details" })).toBeInTheDocument();
  });

  it("Should distinguish a refused send from an admitted message", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          role: "tool_result",
          toolName: "compozy__session_prompt",
          toolInput: { message: "Ship the notes" },
          toolResult: {
            rawOutput: { error: { code: "session_archived", message: "The session is archived." } },
          },
        })}
      />
    );
    expect(queryToolName()).toHaveTextContent("Tried to send a message");
    expect(queryPreview()).toHaveTextContent("Ship the notes");
    expect(queryRoot()).toHaveAttribute("data-status", "absorbed");
  });

  it("Should distinguish a successful status read from the subagent outcome and a pending cancellation", () => {
    const message = makeToolMessage({
      role: "tool_result",
      toolName: "mcp__compozy-hosted-tools__compozy__subagent_status",
      toolInput: { subagent_id: "sub-1" },
      toolResult: {
        stdout: JSON.stringify({
          status: "failed",
          title: "Review billing",
          error: "No workspace selected.",
        }),
      },
    });
    const view = render(<SessionToolCallRow message={message} defaultExpanded />);
    expect(queryRoot()).toHaveAttribute("data-status", "success");
    expect(queryPreview()).toHaveTextContent("Failed · Review billing");
    expect(queryBody()).toHaveTextContent("No workspace selected.");
    view.rerender(
      <SessionToolCallRow
        message={{
          ...message,
          toolName: "compozy__subagent_cancel",
          toolResult: { rawOutput: { subagent_id: "sub-1", status: "cancel_requested" } },
        }}
      />
    );
    expect(queryToolName()).toHaveTextContent("Requested cancellation");
    expect(queryPreview()).toHaveTextContent("Stopping…");
  });

  it("Should keep an acknowledged empty delegation settled while the parent continues", () => {
    // Invariant: receiving a result ends its spinner even without output content.
    // Owner: tool-row presentation; canonical suite: this file.
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          role: "tool_result",
          toolName: "compozy__subagent_delegate",
          toolInput: { task: "Write documentation" },
          toolResult: undefined,
        })}
      />
    );
    expect(queryRoot()?.getAttribute("data-status")).toBe("empty");
  });

  it("Should render the pending row state (muted, no glyph) for an in-flight tool with empty input", () => {
    render(<SessionToolCallRow message={makeToolMessage({ toolInput: {} })} />);
    expect(queryRoot()?.getAttribute("data-status")).toBe("pending");
    expect(queryStatusIndicator()).toBeNull();
  });

  it("Should map an in-flight tool with input to the running row state with a Spinner", () => {
    render(<SessionToolCallRow message={makeToolMessage()} />);
    expect(queryRoot()?.getAttribute("data-status")).toBe("running");
    const indicator = queryStatusIndicator();
    expect(indicator?.getAttribute("data-status")).toBe("running");
    expect(indicator?.getAttribute("aria-label")).toBe("Running");
    expect(indicator).not.toHaveClass("text-success");
    expect(indicator).not.toHaveClass("text-destructive");
    expect(screen.getByRole("status", { name: "Running" })).toBe(indicator);
    expect(queryToolName()).toHaveTextContent(/^Reading$/);
    expect(queryPreview()).toHaveTextContent("/src/main.ts");
    expect(queryPreview()).toHaveAttribute("data-variant", "chip");
  });

  it("Should read a resultless tool as an absorbed failure once the owning turn settles", () => {
    render(<SessionToolCallRow message={makeToolMessage()} turnSettled />);

    // No result after the turn settled is a failure the turn moved past, not
    // the failure that ended it (ADR-009): subtle ×, never danger.
    expect(queryRoot()).toHaveAttribute("data-status", "absorbed");
    expect(queryStatusIndicator()).toHaveAttribute("aria-label", "Failed");
    expect(queryToolName()).toHaveTextContent(/^Read$/);
    expect(queryPreview()).toHaveTextContent("/src/main.ts");
  });

  // Completion is the resting state: success carries no glyph, the verb and
  // its object read the call, and the trigger still names the state.
  it("Should map meaningful output to the success row state with no glyph", () => {
    render(<SessionToolCallRow message={makeToolMessage({ toolResult: { content: "file" } })} />);
    expect(queryRoot()?.getAttribute("data-status")).toBe("success");
    expect(queryStatusIndicator()).toBeNull();
    expect(
      screen.getByRole("button", { name: /Toggle tool call \(success\)/ })
    ).toBeInTheDocument();
    expect(queryToolName()).toHaveTextContent(/^Read$/);
    expect(queryPreview()).toHaveTextContent("/src/main.ts");
  });

  it("Should expose a successful file diff through the expandable trigger description", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Edit",
          toolInput: {
            file_path: "/src/main.ts",
            old_string: "before",
            new_string: "after",
          },
          toolResult: { content: "updated" },
        })}
      />
    );

    expect(document.querySelector('[data-slot="tool-call-row-stat"]')).toHaveTextContent("+1−1");
    expect(screen.getByRole("button", { name: /1 addition, 1 deletion/ })).toBeInTheDocument();
  });

  it("Should promote a neutral tool to success only once the turn settles, never before", () => {
    const message = makeToolMessage({ toolResult: {} });
    const { rerender } = render(<SessionToolCallRow message={message} turnSettled={false} />);
    expect(queryRoot()?.getAttribute("data-status")).toBe("empty");
    expect(queryStatusIndicator()).toBeNull();

    rerender(<SessionToolCallRow message={message} turnSettled />);
    expect(queryRoot()?.getAttribute("data-status")).toBe("success");
    expect(queryStatusIndicator()).toBeNull();
  });

  it("Should map a runtime error to failed with a neutral heading and the original target", async () => {
    const user = userEvent.setup();
    // Danger only when the failure ended the turn (ADR-009).
    render(
      <SessionToolCallRow
        message={makeToolMessage({ toolResult: { error: "not found" }, toolError: true })}
        turnFailed
      />
    );
    expect(queryRoot()?.getAttribute("data-status")).toBe("failed");
    const indicator = queryStatusIndicator();
    expect(indicator?.getAttribute("data-status")).toBe("failed");
    expect(indicator?.getAttribute("aria-label")).toBe("Error");
    expect(indicator?.getAttribute("class")).toContain("text-destructive");
    expect(screen.getByRole("img", { name: "Error" })).toBe(indicator);
    // The verb keeps its tense and the row text never turns danger — the ×
    // glyph plus the original target carry the failure.
    expect(queryToolName()).toHaveTextContent(/^Read$/);
    expect(queryToolName()?.className).not.toContain("text-destructive");
    expect(document.querySelector('[data-slot="tool-call-row-preview"]')).toHaveTextContent(
      "/src/main.ts"
    );
    // Failed rows stay collapsed; expanding reveals the error detail.
    expect(document.querySelector('[data-slot="tool-call-row-error"]')).toBeNull();
    await user.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    expect(document.querySelector('[data-slot="tool-call-row-error"]')).toHaveTextContent(
      "not found"
    );
  });

  // ADR-009 / US-026.AC-3: a failure the turn absorbed is information — subtle ×
  // plus the word "failed" — never the danger glyph.
  it("Should read an absorbed failure as a subtle × with the word failed, not danger", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Bash",
          toolInput: { command: "deploy" },
          toolResult: { stderr: "bash: deploy: command not found" },
        })}
      />
    );
    expect(queryRoot()?.getAttribute("data-status")).toBe("absorbed");
    const indicator = queryStatusIndicator();
    expect(indicator?.getAttribute("aria-label")).toBe("Failed");
    expect(indicator?.getAttribute("class")).toContain("text-subtle");
    expect(indicator?.getAttribute("class")).not.toContain("text-destructive");
    expect(screen.getByTestId("tool-call-state-word")).toHaveTextContent("failed");
    const headingEl = queryToolName();
    expect(headingEl).toHaveTextContent(/^Ran$/);
    expect(headingEl?.className).not.toContain("text-destructive");
    expect(headingEl?.className).toContain("text-subtle");
    expect(queryPreview()).toHaveTextContent(/^deploy$/);
  });

  // COPY.md "Subagent Terms": the subagent family names a failed attempt ("Tried to …");
  // every other tool keeps its verb tense, as above.
  it("Should name a failed subagent tool call as an attempt and a settled one in the past", () => {
    const { rerender } = render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "compozy__subagent_delegate",
          toolInput: { title: "Run the checkout e2e suite" },
          toolResult: { error: "The codex runtime isn't installed in this workspace." },
          toolError: true,
        })}
      />
    );
    expect(queryToolName()).toHaveTextContent("Tried to delegate a subagent");
    rerender(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "compozy__subagent_status",
          toolInput: { subagent_id: "sub-1" },
          toolResult: { stdout: "running" },
        })}
      />
    );
    expect(queryToolName()).toHaveTextContent("Read subagent status");
  });

  it("Should preserve the path and show a generic error in details when the runtime supplies no error body", async () => {
    const user = userEvent.setup();
    render(<SessionToolCallRow message={makeToolMessage({ toolError: true })} />);

    expect(queryRoot()).toHaveAttribute("data-status", "absorbed");
    expect(queryPreview()).toHaveTextContent("/src/main.ts");
    await user.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    expect(document.querySelector('[data-slot="tool-call-row-error"]')).toHaveTextContent(
      "Tool call failed"
    );
  });

  it("Should keep stderr out of the file preview", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Read",
          toolError: true,
          toolResult: { stderr: "read denied\nworkspace is read-only" },
        })}
      />
    );

    expect(queryPreview()).toHaveTextContent("/src/main.ts");
  });

  // ADR-009: the call that was running when the operator stopped the turn reads
  // "stopped" in settled ink, with no glyph at all.
  it("Should read a call cut by the operator's stop as stopped with no glyph", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({ toolName: "Bash", toolInput: { command: "go test" } })}
        interrupted
        turnSettled
      />
    );
    expect(queryRoot()).toHaveAttribute("data-status", "stopped");
    expect(queryStatusIndicator()).toBeNull();
    expect(screen.getByTestId("tool-call-state-word")).toHaveTextContent("stopped");
    expect(queryToolName()).toHaveTextContent(/^Ran$/);
    expect(queryPreview()).toHaveTextContent("go test");
  });

  it("Should toggle the specialized output body by click and keyboard", async () => {
    const user = userEvent.setup();
    render(<SessionToolCallRow message={makeToolMessage()} />);
    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    expect(rowTrigger).not.toBeNull();
    expect(rowTrigger).toHaveAttribute("aria-expanded", "false");
    expect(queryBody()).toBeNull();

    await user.click(rowTrigger as HTMLElement);
    expect(queryBody()).not.toBeNull();
    expect(screen.getByTestId("read-content")).toHaveTextContent("/src/main.ts");

    // SUT_IS_CORRECT_BECAUSE native buttons own Enter/Space activation; userEvent
    // exercises the browser interaction instead of bypassing it with keydown only.
    (rowTrigger as HTMLElement).focus();
    await user.keyboard("{Enter}");
    expect(queryBody()).toBeNull();
    await user.keyboard(" ");
    expect(queryBody()).not.toBeNull();
  });

  it("Should keep the body open when interacting inside it so text selection stays safe", () => {
    render(<SessionToolCallRow message={makeToolMessage({ toolResult: { content: "abc" } })} />);
    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    fireEvent.click(rowTrigger as HTMLElement);
    expect(rowTrigger).toHaveAttribute("aria-expanded", "true");
    expect(queryBody()).not.toBeNull();

    const body = queryBody();
    expect(body).not.toBeNull();
    fireEvent.pointerDown(body as HTMLElement);
    fireEvent.click(body as HTMLElement);

    expect(rowTrigger).toHaveAttribute("aria-expanded", "true");
    expect(queryBody()).not.toBeNull();
  });

  it("Should render a supervised terminal as one collapsed tool row with no screen", async () => {
    // Invariant: a finished terminal call reads like every other tool row —
    // verb, the terminal's name, one outcome — and its screen stays closed.
    render(
      terminalRow(
        terminalMessage(
          { exit_code: 0, duration_ms: 161_000, output: "VITE ready in 412 ms" },
          { command: "bun run dev", title: "dev server" }
        ),
        { expanded: false }
      )
    );

    const row = await screen.findByTestId("tool-call-row");
    expect(row).toHaveAttribute("data-terminal-id", TERMINAL_ID);
    expect(queryToolName()).toHaveTextContent("Used terminal");
    expect(queryPreview()).toHaveTextContent("dev server");
    expect(row).toHaveTextContent("2m 41s");
    expect(queryStatusIndicator()).toBeNull();
    expect(queryBody()).toBeNull();
    expect(row.querySelector("[data-slot='terminal-view']")).toBeNull();
    expect(row).not.toHaveTextContent("Succeeded");
  });

  it.each([
    ["resolved", "work"],
    ["still loading", undefined],
  ])(
    "Should open the terminal beside the session, bound to its project, with its scope %s",
    async (_state, profileName) => {
      // Invariant: the transcript's open action binds the window to the session's
      // project, so an All projects desktop resolves the terminal — live or reaped —
      // instead of an unbound window that lands on the launcher (#1712). The
      // project comes from the transcript itself, before the session detail settles.
      const { shell, userOpen } = terminalShell();
      render(
        terminalRow(terminalMessage({ exit_code: 0, output: "done" }), {
          profileName,
          expanded: false,
          shell,
        })
      );

      fireEvent.click(await screen.findByTestId(`session-terminal-open-${TERMINAL_ID}`));
      expect(userOpen).toHaveBeenCalledWith({
        app: "terminal",
        instanceKey: TERMINAL_ID,
        route: {
          pathname: `/terminal/${encodeURIComponent(TERMINAL_ID)}`,
          search: { workspace: "ws-atlas" },
        },
        placement: "split",
      });
    }
  );

  it("Should offer Stop beside a program that runs and stop its terminal", async () => {
    const terminal = ownedTerminal(AGENT_RUNNING_TERMINAL);
    render(
      terminalRow(openedMessage(terminal.id), {
        profileName: "work",
        catalog: [terminal],
        expanded: false,
        shell: terminalShell().shell,
      })
    );

    const stop = await screen.findByTestId(`session-terminal-stop-${terminal.id}`);
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "running");
    fireEvent.click(stop);
    await waitFor(() =>
      expect(stopTerminal).toHaveBeenCalledWith(
        { workspaceId: "ws-atlas", profile: "work", computerId: "local" },
        terminal
      )
    );
  });

  it("Should rest once an opened shell is back at its prompt", async () => {
    const terminal = ownedTerminal(AGENT_IDLE_TERMINAL);
    render(
      terminalRow(openedMessage(terminal.id), {
        profileName: "work",
        catalog: [terminal],
        expanded: false,
        shell: terminalShell().shell,
      })
    );

    expect(await screen.findByTestId(`session-terminal-open-${terminal.id}`)).toBeInTheDocument();
    expect(queryStatusIndicator()).toBeNull();
    expect(screen.queryByTestId(`session-terminal-stop-${terminal.id}`)).toBeNull();
  });

  it.each(["card", "terminal"])(
    "Should lead a terminal that waits for input to its %s",
    async destination => {
      // Invariant: the question outranks the running mark, and its mark goes to the card that asks
      // it. Without a card on screen it goes to the terminal, which asks the same question.
      const terminal = ownedTerminal(AGENT_SUDO_TERMINAL);
      const { shell, userOpen } = terminalShell();
      const { container } = render(
        <>
          {terminalRow(openedMessage(terminal.id), {
            profileName: "work",
            catalog: [terminal],
            requests: [DETECTED_PASSWORD_REQUEST],
            expanded: false,
            shell,
          })}
          {destination === "card" ? (
            <SessionTerminalInputList
              canAnswer
              items={[{ request: DETECTED_PASSWORD_REQUEST, state: { kind: "waiting" } }]}
              onAnswer={vi.fn()}
              onLeave={vi.fn()}
              onRefuse={vi.fn()}
              sessionId="sess-77ab"
            />
          ) : null}
        </>
      );

      const mark = await screen.findByTestId(
        `session-terminal-input-mark-${DETECTED_PASSWORD_REQUEST.id}`
      );
      expect(queryStatusIndicator()).toBeNull();
      mark.focus();
      fireEvent.click(mark);
      if (destination === "card") {
        expect(container.querySelector("[data-terminal-answer]")).toHaveFocus();
        expect(userOpen).not.toHaveBeenCalled();
      } else {
        expect(userOpen).toHaveBeenCalledWith(
          expect.objectContaining({ instanceKey: terminal.id, placement: "split" })
        );
      }
    }
  );

  it("Should intercept a hosted-MCP terminal open carrying a string envelope", async () => {
    render(
      artifactRow(
        "ws-terminal",
        makeToolMessage({
          toolName: "mcp__compozy-hosted-tools__compozy__terminal_open",
          toolInput: {},
          toolResult: {
            rawOutput: {
              content: '{"terminal_id":"term-51e7b88e4515"}',
              raw_output: '{"terminal_id":"term-51e7b88e4515"}',
            },
          },
        })
      )
    );

    // An open without an exit is a terminal that is still there.
    expect(await screen.findByTestId("tool-call-row")).toHaveAttribute(
      "data-terminal-id",
      "term-51e7b88e4515"
    );
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "running");
  });

  it("Should show an explicit empty state, never the tool envelope, when nothing was printed", async () => {
    // The reported case: the agent stopped waiting before any output arrived.
    // MCP serializes the envelope into `content`; it must never read as output.
    const envelope = {
      terminal_id: TERMINAL_ID,
      command_id: "cmd-1",
      duration_ms: 0,
      exit_code: null,
      output: "",
      signal: null,
      still_running: true,
      truncated: false,
      untrusted: true,
    };
    const { container } = render(
      terminalRow(
        makeToolMessage({
          toolName: "compozy__terminal_exec",
          toolInput: { command: "bun run test" },
          toolResult: { content: JSON.stringify(envelope), rawOutput: { structured: envelope } },
        })
      )
    );

    expect(await screen.findByTestId("terminal-content-empty")).toHaveTextContent("No output yet");
    expect(container).not.toHaveTextContent("command_id");
    expect(container.querySelector("[data-slot='terminal-view']")).toBeNull();
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "running");
  });

  it("Should state a non-zero exit once, as a plain code beside the settled mark", async () => {
    render(terminalRow(terminalMessage({ exit_code: 1, duration_ms: 4_200, output: "FAIL" })));

    const row = await screen.findByTestId("tool-call-row");
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "absorbed");
    expect(row.querySelector("[data-slot='tool-call-row-stat']")).toHaveTextContent("exit 1 · 4s");
    expect(row).not.toHaveTextContent(/finished with errors|failed/i);
  });

  it("Should finish a still-running envelope when the catalog already exited", async () => {
    render(
      terminalRow(
        terminalMessage(
          { output: "Connection to staging closed.", still_running: true },
          { command: "ssh staging" },
          SSH_STAGING_TERMINAL.id
        ),
        {
          profileName: "work",
          catalog: [
            { ...SSH_STAGING_TERMINAL, exit: { ...SSH_STAGING_TERMINAL.exit!, code: 255 } },
          ],
        }
      )
    );

    // The catalog's exit is the runtime's truth: one outcome, its own span.
    const row = await screen.findByTestId("tool-call-row");
    await waitFor(() => expect(queryPreview()).toHaveTextContent("ssh staging"));
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "absorbed");
    expect(row.querySelector("[data-slot='tool-call-row-stat']")).toHaveTextContent(
      "exit 255 · 12m"
    );
    await waitFor(() =>
      expect(row.querySelector("[data-live]")).toHaveAttribute("data-live", "false")
    );
  });

  it("Should title a terminal from the catalog or a human name, never the argv", async () => {
    render(
      terminalRow(terminalMessage({ exit_code: 0, output: "ok" }, { command: "bun run dev" }), {
        expanded: false,
      })
    );

    await screen.findByTestId("tool-call-row");
    expect(queryPreview()).toBeNull();
    expect(screen.queryByText("bun run dev")).not.toBeInTheDocument();
  });

  it("Should stream a catalog-confirmed running PTY in the session's own profile", async () => {
    render(
      terminalRow(terminalMessage({ output: "VITE ready", still_running: true }), {
        profileName: "work",
        catalog: [DEV_SERVER_TERMINAL],
      })
    );

    await waitFor(() =>
      expect(
        document.querySelector(`[data-testid='session-terminal-block-${TERMINAL_ID}']`)
      ).toHaveAttribute("data-live", "true")
    );
    expect(queryPreview()).toHaveTextContent("dev server");
    expect(queryStatusIndicator()).toHaveAttribute("data-status", "running");
  });

  it.each(["pipe", "missing", "unknown profile"])(
    "Should keep the recorded screen without a socket for a %s terminal",
    async mode => {
      render(
        terminalRow(
          terminalMessage({ output: "retained output", still_running: true }),
          mode === "unknown profile"
            ? {}
            : {
                profileName: "work",
                catalog: mode === "pipe" ? [{ ...DEV_SERVER_TERMINAL, mode: "pipe" }] : [],
              }
        )
      );

      await waitFor(() =>
        expect(
          document.querySelector(`[data-testid='session-terminal-block-${TERMINAL_ID}']`)
        ).toHaveAttribute("data-live", "false")
      );
    }
  );

  it("Should render the specialized output dispatcher inside the inline body", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Bash",
          toolInput: { command: "printf abc" },
          toolResult: { stdout: "abc" },
        })}
      />
    );
    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    fireEvent.click(rowTrigger as HTMLElement);

    expect(screen.getByTestId("bash-command")).toHaveTextContent("$ printf abc");
    expect(queryBody()).toHaveTextContent("abc");
  });

  it("Should preserve the Edit output renderer inside the inline body", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Edit",
          toolInput: {
            file_path: "/src/app.ts",
            old_string: "const oldValue = true;",
            new_string: "const oldValue = false;",
          },
          toolResult: { content: "Applied patch successfully." },
        })}
      />
    );

    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    fireEvent.click(rowTrigger as HTMLElement);

    expect(screen.getByTestId("edit-content")).toBeInTheDocument();
    expect(queryBody()).toHaveTextContent("/src/app.ts");
    expect(queryBody()).toHaveTextContent("const oldValue = true;");
    expect(queryBody()).toHaveTextContent("const oldValue = false;");
  });

  it("Should show structured MCP parameters and results", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "mcp__context7__resolve-library-id",
          toolInput: { libraryName: "react" },
          toolResult: { content: "/websites/react_dev" },
        })}
      />
    );

    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    fireEvent.click(rowTrigger as HTMLElement);

    expect(queryToolName()).toHaveTextContent("Used resolve library id");
    expect(queryRoot()?.querySelector('[data-slot="pill"]')).toHaveTextContent("context7");
    // Input and output each sit under their own label — never the input under "Output".
    expect(document.querySelector('[data-slot="tool-call-row-input"]')).toHaveTextContent(
      "libraryNamereact"
    );
    expect(document.querySelector('[data-slot="tool-call-row-output"]')).toHaveTextContent(
      "/websites/react_dev"
    );
  });

  // Invariant: the reader opens one payload at a time, also when a parameter and a result field
  // have the same name. The row comes back with exactly that one open.
  it("Should come back with the one payload that the reader opened", () => {
    const queryClient = new QueryClient();
    const body = Array.from({ length: 300 }, (_, index) => `line ${index}`).join("\n");
    const row = () => (
      <QueryClientProvider client={queryClient}>
        <TranscriptDisclosuresProvider sessionId="sess-payloads">
          <SessionToolCallRow
            message={makeToolMessage({
              toolName: "mcp__notes__update",
              toolInput: { body },
              toolResult: { content: JSON.stringify({ body }) },
            })}
          />
        </TranscriptDisclosuresProvider>
      </QueryClientProvider>
    );
    const showAll = () => screen.getAllByTestId("detail-payload-show-all");

    const first = render(row());
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    expect(showAll()).toHaveLength(2);
    fireEvent.click(showAll()[0]!);
    first.unmount();

    render(row());
    expect(showAll().map(button => button.getAttribute("aria-expanded"))).toEqual([
      "true",
      "false",
    ]);
  });

  // Invariant: an opened row never hides a field its payload carries.
  it("Should keep a title-named shell tool's extra fields on the generic renderer", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Terminal",
          toolInput: { command: "bun test", cwd: "/repo/web", timeout: 120 },
          toolResult: { stdout: "ok" },
        })}
      />
    );
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);

    expect(queryToolName()).toHaveTextContent(/^Ran$/);
    expect(document.querySelector('[data-slot="tool-call-row-input"]')).toHaveTextContent(
      '"cwd": "/repo/web"'
    );
    expect(document.querySelector('[data-slot="tool-call-row-output"]')).toHaveTextContent("ok");
  });

  it("Should keep a title-named shell tool's description on the generic renderer", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Terminal",
          toolInput: { command: "bun test", description: "Run the web suite" },
          toolResult: { stdout: "ok" },
        })}
      />
    );
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);

    expect(document.querySelector('[data-slot="tool-call-row-input"]')).toHaveTextContent(
      '"description": "Run the web suite"'
    );
  });

  it("Should render a title-named shell tool through the command view when it holds the payload", () => {
    render(
      <SessionToolCallRow
        message={makeToolMessage({
          toolName: "Terminal",
          toolInput: { command: "bun test" },
          toolResult: { stdout: "ok" },
        })}
      />
    );
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);

    expect(screen.getByTestId("bash-command")).toHaveTextContent("$ bun test");
  });

  it("Should render specialized tool output while the tool is still running", () => {
    render(<SessionToolCallRow message={makeToolMessage()} />);
    const rowTrigger = document.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]');
    fireEvent.click(rowTrigger as HTMLElement);

    expect(document.querySelector('[data-slot="tool-call-row-input"]')).toBeNull();
    expect(screen.getByTestId("read-content")).toHaveTextContent("/src/main.ts");
  });

  it("Should copy the structured tool payload from the trailing actions cluster", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    render(<SessionToolCallRow message={makeToolMessage({ toolResult: { content: "abc" } })} />);

    fireEvent.click(screen.getByRole("button", { name: "Copy tool details" }));

    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    const payload = JSON.parse(writeText.mock.calls[0]?.[0] as string) as {
      tool: string;
      input: Record<string, unknown>;
      output: Record<string, unknown>;
    };
    expect(payload.tool).toBe("Read");
    expect(payload.input.file_path).toBe("/src/main.ts");
    expect(payload.output.content).toBe("abc");
  });

  // Invariant: a row builds the text of its complete input and output only when the reader asks for
  // it. Hundreds of closed rows mount while the reader scrolls.
  it("Should serialize the payload only for Copy and for the open raw view", () => {
    const serialize = vi.fn(() => ({ command: "ls" }));
    const toolInput: Record<string, unknown> = { command: "ls" };
    Object.defineProperty(toolInput, "toJSON", { value: serialize });
    render(
      <SessionToolCallRow
        message={makeToolMessage({ toolName: "Bash", toolInput, toolResult: { stdout: "a.txt" } })}
      />
    );
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    expect(screen.getByTestId("bash-command")).toBeInTheDocument();
    expect(serialize).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId("tool-call-raw-toggle"));
    expect(serialize).toHaveBeenCalled();
    expect(screen.getByTestId("tool-call-inspector")).toHaveTextContent('"tool": "Bash"');
  });

  it("Should start a long raw payload with its head", () => {
    const toolInput = { command: "ls", note: "z".repeat(300_000) };
    render(<SessionToolCallRow message={makeToolMessage({ toolName: "Bash", toolInput })} />);
    fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]') as HTMLElement);
    fireEvent.click(screen.getByTestId("tool-call-raw-toggle"));
    expect(screen.getByTestId("detail-payload-note")).toHaveTextContent(
      "Showing the first 64 KB of 293 KB"
    );
  });

  it("Should append each artifact byte page once and decode UTF-8 only after concatenation", async () => {
    const user = userEvent.setup();
    const fullResult = JSON.stringify({ content: [{ type: "text", text: "ação D6 complete" }] });
    const resultBytes = new TextEncoder().encode(fullResult);
    const multibyteStart = resultBytes.findIndex(byte => byte === 0xc3);
    expect(multibyteStart).toBeGreaterThan(0);
    const splitOffset = multibyteStart + 1;
    const chunks = [resultBytes.slice(0, splitOffset), resultBytes.slice(splitOffset)];
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = requestURL(input);
      const offset = Number(url.searchParams.get("offset") ?? "0");
      const chunk = offset === 0 ? chunks[0] : chunks[1];
      if (!chunk) throw new Error(`Unexpected artifact offset ${offset}`);
      const nextOffset = offset + chunk.byteLength;
      return new Response(
        JSON.stringify({
          artifact: { uri: ARTIFACT_URI_A, bytes: resultBytes.byteLength },
          offset,
          bytes: chunk.byteLength,
          total_bytes: resultBytes.byteLength,
          data_base64: encodedBytes(chunk),
          next_offset: nextOffset,
          eof: nextOffset === resultBytes.byteLength,
        }),
        { headers: { "Content-Type": "application/json" } }
      );
    });

    render(artifactRow("ws-artifact-a", truncatedMessage()));
    await user.click(screen.getByRole("button", { name: "Open full result" }));
    const loadMore = await screen.findByRole("button", { name: "Load more" });
    await user.click(loadMore);

    await waitFor(() => {
      // Pages append into the same plain mono pre — content loads in place.
      expect(screen.getByTestId("full-tool-result").textContent).toBe(fullResult);
    });
    expect(screen.queryByRole("button", { name: "Load more" })).not.toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(requestURL(fetchMock.mock.calls[0]![0]).pathname).toBe(
      `/api/workspaces/ws-artifact-a/tool-artifacts/${ARTIFACT_ID_A}`
    );
    expect(requestURL(fetchMock.mock.calls[0]![0]).searchParams.get("offset")).toBe("0");
    expect(requestURL(fetchMock.mock.calls[1]![0]).searchParams.get("offset")).toBe(
      String(splitOffset)
    );
  });

  it("Should isolate retained-result pages by workspace and artifact identity", async () => {
    const user = userEvent.setup();
    const queryClient = createQueryClient();
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url = requestURL(input);
      const workspace = url.pathname.includes("ws-artifact-b") ? "ws-artifact-b" : "ws-artifact-a";
      const uri = workspace === "ws-artifact-b" ? ARTIFACT_URI_B : ARTIFACT_URI_A;
      const bytes = new TextEncoder().encode(JSON.stringify({ workspace }));
      return new Response(
        JSON.stringify({
          artifact: { uri, bytes: bytes.byteLength },
          offset: 0,
          bytes: bytes.byteLength,
          total_bytes: bytes.byteLength,
          data_base64: encodedBytes(bytes),
          next_offset: bytes.byteLength,
          eof: true,
        }),
        { headers: { "Content-Type": "application/json" } }
      );
    });
    const { rerender } = render(
      artifactRow("ws-artifact-a", truncatedMessage(ARTIFACT_URI_A), queryClient)
    );
    await user.click(screen.getByRole("button", { name: "Open full result" }));
    await waitFor(() =>
      expect(screen.getByTestId("full-tool-result")).toHaveTextContent("ws-artifact-a")
    );

    rerender(artifactRow("ws-artifact-b", truncatedMessage(ARTIFACT_URI_B), queryClient));
    await waitFor(() =>
      expect(screen.getByTestId("full-tool-result")).toHaveTextContent("ws-artifact-b")
    );
    expect(screen.getByTestId("full-tool-result")).not.toHaveTextContent("ws-artifact-a");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(requestURL(fetchMock.mock.calls[1]![0]).pathname).toBe(
      `/api/workspaces/ws-artifact-b/tool-artifacts/${ARTIFACT_ID_B}`
    );
  });

  it("Should keep the bounded preview visible when the retained result is unavailable", async () => {
    const user = userEvent.setup();
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ error: { code: "tool_not_found", message: "not found" } }), {
        status: 404,
        headers: { "Content-Type": "application/json" },
      })
    );

    render(artifactRow("ws-artifact-a", truncatedMessage()));
    expect(screen.getByText("bounded preview")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Open full result" }));

    // Load failure is a danger text line — never an Alert card — and a gone
    // artifact (404) offers no Retry.
    expect(await screen.findByTestId("artifact-error")).toHaveTextContent(
      "This retained result is no longer available"
    );
    expect(screen.getByText("bounded preview")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
  });

  // Invariant (BUG-20260906-find-specialized-tool-field): a find reveal names the field the
  // daemon matched; the row opens and renders that field's whole raw payload beside the
  // tool's own display, so the searched text is on screen even when the specialized
  // renderer never shows it or the bounded preview would have cut it. Without a reveal the
  // specialized display is unchanged. Owner: SessionToolCallRow. Canonical suite: this file.
  it("Should render the matched raw input beside a specialized Read display on a find reveal", () => {
    const message = makeToolMessage({
      toolInput: { file_path: "notes/ação-café.md", query: "ação λ café" },
      toolResult: { stdout: "# café\n" },
    });
    const revealed = render(
      <SessionToolCallRow message={message} revealOpen revealField="input" />
    );
    expect(screen.getByTestId("read-content")).toHaveTextContent("notes/ação-café.md");
    const matched = screen.getByTestId("tool-matched-field");
    expect(matched).toHaveAttribute("data-field", "input");
    expect(matched).toHaveTextContent("Input");
    expect(matched).toHaveTextContent('"query": "ação λ café"');
    expect(queryRoot()).toHaveAttribute("data-expanded", "true");

    revealed.unmount();

    // Outside navigation the specialized display stands alone.
    render(<SessionToolCallRow message={message} defaultExpanded />);
    expect(screen.getByTestId("read-content")).toBeInTheDocument();
    expect(screen.queryByTestId("tool-matched-field")).not.toBeInTheDocument();
  });

  it("Should reveal a matched output past the bounded preview in full, keeping the strip", () => {
    const lines = Array.from({ length: 260 }, (_, index) =>
      index === 250 ? "needle λ line" : `line ${index + 1}`
    );
    const message = makeToolMessage({
      toolName: "Bash",
      toolInput: { command: "cat notes.txt" },
      toolResult: { stdout: lines.join("\n") },
    });
    render(<SessionToolCallRow message={message} revealOpen revealField="output" />);
    const matched = screen.getByTestId("tool-matched-field");
    expect(matched).toHaveAttribute("data-field", "output");
    expect(matched).toHaveTextContent("needle λ line");
    // The matched payload starts whole; the tool's own bounded display keeps its preview.
    expect(within(matched).getByTestId("detail-payload-note")).toHaveTextContent("All 260 lines");
    expect(within(matched).getByTestId("detail-payload-show-all")).toHaveTextContent("Show less");
    // A header field needs no body payload: title/tool name/file already show.
    render(<SessionToolCallRow message={message} revealOpen revealField="tool_name" />);
    expect(screen.getAllByTestId("tool-matched-field")).toHaveLength(1);
  });
});

// Invariant: title summaries leave the exact title, input, and output available for keyboard disclosure/copy/find.
// Owner: session tool card; canonical suite: tool-call-card.
it("Should disclose a long provider title and copy its exact original payload", async () => {
  const user = userEvent.setup();
  const title = "Inspect fixture\n" + "ação 👩🏽‍💻 ".repeat(80) + "title-tail";
  const message = makeToolMessage({
    toolName: "Bash",
    toolTitle: title,
    toolInput: { command: "printf 'input-tail'" },
    toolResult: { stdout: "output-tail" },
  });
  render(<SessionToolCallRow message={message} turnSettled />);
  expect(queryToolName()).toHaveTextContent(/^Ran$/);
  expect(queryPreview()).not.toHaveTextContent("title-tail");
  const trigger = screen.getByRole("button", { name: /Ran.*Toggle tool call/ });
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(screen.getByLabelText("Tool title").textContent).toBe(title);
  const writeText = vi.spyOn(navigator.clipboard, "writeText");
  await user.click(screen.getByRole("button", { name: "Copy tool details" }));
  await waitFor(() => expect(writeText).toHaveBeenCalled());
  expect(JSON.parse(writeText.mock.calls[0]![0])).toMatchObject({
    tool: "Bash",
    title,
    input: message.toolInput,
    output: message.toolResult,
  });
});

it("Should show a title-only unknown tool in full when find reveals its title", () => {
  const title = "provider description ".repeat(80) + "title-only-tail";
  render(
    <SessionToolCallRow
      message={makeToolMessage({ toolName: title, toolInput: undefined })}
      turnSettled
      revealOpen
      revealField="title"
    />
  );
  expect(screen.getByLabelText("Tool title").textContent).toBe(title);
  expect(queryToolName()).toHaveTextContent("Used tool");
});

it("keeps the failed command on the rail and displays the full script in the inspector", () => {
  const command = 'python3 -c "\nprint(42)"';
  render(
    <SessionToolCallRow
      onRail
      message={makeToolMessage({
        toolName: "Terminal",
        canonicalToolId: "Bash",
        toolOutcome: "failed",
        toolInput: { command },
        toolResult: { stderr: "bad script", rawOutput: { exit_code: 1 } },
      })}
    />
  );
  expect(queryPreview()).toHaveTextContent('python3 -c "…"');
  expect(queryRoot()).toHaveAttribute("data-status", "absorbed");
  expect(queryRoot()?.querySelector('[data-slot="pill"]')).toHaveTextContent("exit 1");
  expect(queryRoot()?.querySelector('[data-family="execute"]')).toBeInTheDocument();
  expect(screen.queryByText("bad script")).toBeNull();
  fireEvent.click(document.querySelector('[data-slot="tool-call-row-trigger"]')!);
  expect(screen.getByTestId("bash-command")).toHaveTextContent("print(42)");
  expect(screen.getByTestId("bash-stderr")).toHaveTextContent("bad script");
  expect(screen.getAllByText("bad script")).toHaveLength(1);
  fireEvent.click(screen.getByTestId("tool-call-raw-toggle"));
  expect(screen.getByTestId("tool-call-inspector")).toHaveTextContent("exit_code");
});

it("shows a repeated command diagnostic once and retains the fallback when there is none", () => {
  const showCommand = (result: NonNullable<UIMessage["toolResult"]>) => (
    <SessionToolCallRow
      defaultExpanded
      message={makeToolMessage({
        toolName: "Bash",
        toolInput: { command: "deploy" },
        toolOutcome: "failed",
        toolResult: result,
      })}
    />
  );
  const { rerender } = render(showCommand({ stderr: "denied", error: "denied" }));
  expect(screen.getAllByText("denied")).toHaveLength(1);
  rerender(showCommand({}));
  expect(document.querySelector('[data-slot="tool-call-row-error"]')).toHaveTextContent(
    "Tool call failed"
  );
});

it("keeps an explicitly completed call green even when stderr mentions an error phrase", () => {
  render(
    <SessionToolCallRow
      turnSettled
      message={makeToolMessage({
        toolName: "Bash",
        toolOutcome: "completed",
        toolInput: { command: "git status" },
        toolResult: { stdout: "ok", stderr: "warning: no such file or directory" },
      })}
    />
  );
  expect(queryRoot()).toHaveAttribute("data-status", "success");
  expect(queryStatusIndicator()).toBeNull();
});
it.each(["declined", "timed_out"])("renders just one %s badge", toolOutcome => {
  render(
    <SessionToolCallRow
      message={makeToolMessage({
        toolName: "Bash",
        toolInput: { command: "deploy" },
        toolOutcome,
        toolError: true,
      })}
    />
  );
  expect(queryToolName()).toHaveTextContent(/^Run$/);
  expect(
    queryRoot()?.querySelectorAll('[data-slot="pill"][data-status="' + toolOutcome + '"]')
  ).toHaveLength(1);
  expect(screen.queryByTestId("tool-call-state-word")).toBeNull();
});

// The Go projection and the web adapter share these wire parts. Exercise validation, the
// assistant-ui conversion, the timeline and the actual row before comparing visible facts.
type ToolFixture = {
  name: string;
  inline: Record<string, unknown>;
  reference: Record<string, unknown>;
};
const cardFixtures: ToolFixture[] = JSON.parse(
  readFileSync(
    join(__dirname, "../../../../../../packages/client-core/testdata/tool-details.json"),
    "utf8"
  )
);

async function projectTool(part: Record<string, unknown>, generation = 2) {
  const entries = await normalizeTranscriptEntries([
    {
      sequence: 8,
      start_sequence: 4,
      message: { id: "msg-7", role: "assistant", parts: [part] },
    },
  ]);
  const data: SessionTranscriptData = {
    pages: [
      { cursor: 8, epoch: 1, generation, max_sequence: 8, has_older: false, limit: 200, entries },
    ],
    pageParams: [undefined],
  };
  return projectedCard(data);
}

function projectedCard(data: SessionTranscriptData) {
  const message = threadMessagesForTranscript(data)[0];
  if (!message) throw new Error("The transcript lost the tool message");
  const tool = toTimelineParts(message)[0];
  if (tool?.kind !== "tool") throw new Error("The tool did not reach the timeline");
  return { data, message: toolMessageFromPart(tool) };
}

function renderCardScope(
  client: QueryClient,
  projected: Awaited<ReturnType<typeof projectTool>>,
  { computer = "local", profile = "one", expanded = false, inherited = false } = {}
) {
  if (!inherited) {
    client.setQueryData(
      sessionKeys.forComputer(computer).transcript("ws", "session"),
      projected.data
    );
  }
  return (
    <ComputerScopeContext value={computer}>
      <QueryClientProvider client={client}>
        <SessionRuntimeRenderProvider
          sessionId={inherited ? "source" : "session"}
          workspaceId="ws"
          sessionProfileName={profile}
          sessionResolved
        >
          <SessionToolCallRow
            message={projected.message}
            turnSettled={!projected.message.isStreaming}
            defaultExpanded={expanded}
          />
        </SessionRuntimeRenderProvider>
      </QueryClientProvider>
    </ComputerScopeContext>
  );
}

function readFixture() {
  return cardFixtures.find(item => item.name === "read")!;
}

function detailResponse(content: string, generation = 2, partSequence = 1, entrySequence = 8) {
  return Response.json({
    epoch: 1,
    generation,
    updated_sequence: entrySequence,
    part_updated_sequence: partSequence,
    entry_id: "msg-7",
    part: { ...readFixture().inline, output: { type: "tool_result", raw: { content } } },
  });
}

// Apply the Web stream's patch format. Each batch updates the same assistant entry.
async function patchTurn(
  data: SessionTranscriptData,
  index: number,
  part: Record<string, unknown>
) {
  const head = data.pages[0]!;
  const previous = head.entries[0]!;
  const count = previous.message.parts.length;
  const sequence = previous.sequence + 1;
  const update = await normalizeTranscriptEntries([
    {
      ...previous,
      sequence,
      parts_patch: {
        base_sequence: previous.sequence,
        base_count: count,
        part_count: Math.max(index + 1, count),
        indexes: [index],
      },
      message: { ...previous.message, parts: [part] },
    },
  ]);
  const entries = expandTranscriptPatches(data, update);
  if (!entries?.length) throw new Error("The stream rejected the test patch");
  return projectedCard({
    ...data,
    pages: [{ ...head, cursor: sequence, max_sequence: sequence, entries }],
  });
}

function revisedRead(sequence: number) {
  const { details, ...part } = readFixture().reference;
  return {
    ...part,
    details: { ...(details as Record<string, unknown>), updated_sequence: sequence },
  };
}

function retainedResults(client: QueryClient) {
  return client
    .getQueriesData({
      queryKey: [...sessionKeys.detail("ws", "session"), "tool-detail"],
    })
    .filter(([, data]) => data !== undefined);
}

function deferredClipboard() {
  const descriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  const writeText = vi.fn(async (_value: string) => undefined);
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  onTestFinished(() => {
    if (descriptor) Object.defineProperty(navigator, "clipboard", descriptor);
    else Reflect.deleteProperty(navigator, "clipboard");
  });
  return writeText;
}

describe("tool details on demand", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it.each(cardFixtures)("Should preserve the closed $name row and its controls", async fixture => {
    const thumbnail =
      fixture.name === "browser"
        ? vi
            .spyOn(browserApi, "thumbnail")
            .mockResolvedValue(new Blob(["small"], { type: "image/png" }))
        : undefined;
    if (thumbnail) {
      stubBrowserImageURLs();
      onTestFinished(() => {
        thumbnail.mockRestore();
      });
    }
    // Web requests image references in both modes. The shared inline fixture holds the original bytes.
    const inline =
      fixture.name === "image"
        ? {
            ...fixture.inline,
            output: {
              type: "tool_result",
              raw: {},
              tool_images: [
                {
                  mime: "image/png",
                  bytes: 16,
                  digest: "d34fc51dda458d69f127e5101ee73205ce54d85f59ad952b9b5b2d13c4197d92",
                },
              ],
            },
          }
        : fixture.inline;
    async function closed(part: Record<string, unknown>) {
      const projected = await projectTool(part);
      const view = render(renderCardScope(createQueryClient(), projected));
      await waitFor(() => expect(queryRoot()).toBeInTheDocument());
      // The row mounts before its thumbnail. Compare both modes after the same image is ready.
      if (thumbnail) {
        const trigger = await within(view.container).findByRole("button", {
          name: "Open the image of Home",
        });
        expect(trigger).toBeEnabled();
        await waitFor(() =>
          expect(trigger.querySelector("img")).toHaveAttribute("src", "blob:page")
        );
        expect(thumbnail).toHaveBeenLastCalledWith(
          { workspaceId: "ws", computerId: "local", profile: "one" },
          "bart_2B",
          480,
          expect.any(AbortSignal)
        );
      }
      const row = queryRoot()!;
      if (fixture.name === "read-without-output") {
        expect(projected.data.pages[0]!.entries[0]!.message.parts[0]).not.toHaveProperty("output");
        expect(projected.message.role).toBe("tool_result");
        expect(row).toHaveAttribute("data-status", "success");
        expect(queryPreview()).toHaveTextContent("x.go");
        expect(row.querySelector('[data-slot="tool-call-row-trigger"]')).toBeNull();
      }
      const facts = {
        text: row.textContent,
        status: row.dataset.status,
        family: row.querySelector("[data-family]")?.getAttribute("data-family"),
        expanded: row.dataset.expanded,
        terminal: row.closest("[data-terminal-id]")?.getAttribute("data-terminal-id"),
        actions: Array.from(view.container.querySelectorAll("button"), button =>
          button.getAttribute("aria-label")
        ),
        images: Array.from(view.container.querySelectorAll("img"), image =>
          image.getAttribute("src")
        ),
      };
      view.unmount();
      return facts;
    }
    expect(await closed(fixture.reference)).toEqual(await closed(inline));
    if (thumbnail) expect(thumbnail).toHaveBeenCalledTimes(2);
  });

  it("Should wait for a default-open row to enter the viewport", async () => {
    const fetch = vi.fn(async () => detailResponse("Visible file"));
    vi.stubGlobal("fetch", fetch);
    let intersect!: (isIntersecting: boolean) => void;
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
          intersect = isIntersecting => callback([{ isIntersecting }]);
        }
        observe() {}
        disconnect() {}
      }
    );
    const projected = await projectTool(readFixture().reference);
    render(renderCardScope(createQueryClient(), projected, { expanded: true }));
    expect(queryBody()).toBeInTheDocument();
    act(() => intersect(false));
    expect(fetch).not.toHaveBeenCalled();
    act(() => intersect(true));
    await screen.findByText("Visible file");
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("Should load once, keep its disclosure and translate loading and retry in place", async () => {
    const locale = getLocalePreference();
    onTestFinished(() => {
      act(() => {
        setLocalePreference(locale);
      });
    });
    const answer = createDeferred<Response>();
    const fetch = vi
      .fn((_request: RequestInfo | URL) => answer.promise)
      .mockImplementationOnce(() => answer.promise)
      .mockImplementationOnce(async () => detailResponse("Full file body"));
    vi.stubGlobal("fetch", fetch);
    const projected = await projectTool(readFixture().reference);
    expect(projected.message.toolRevision).toEqual({
      entryId: "msg-7",
      epoch: 1,
      generation: 2,
      sequence: 1,
    });
    render(renderCardScope(createQueryClient(), projected));
    expect(fetch).not.toHaveBeenCalled();
    const toggle = queryRoot()!.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!;
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.queryByLabelText("Loading tool details…")).toBeNull();
    await screen.findByLabelText("Loading tool details…");
    const url = requestURL(fetch.mock.calls[0]![0]);
    expect(url.pathname).toBe("/api/workspaces/ws/sessions/session/transcript/tools/call-read");
    expect(url.searchParams.get("entry_id")).toBe("msg-7");
    expect(url.searchParams.get("tool_images")).toBe("reference");
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(screen.getByLabelText("Carregando detalhes da ferramenta…")).toBeInTheDocument();
    answer.resolve(Response.json({ error: "offline" }, { status: 503 }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Não foi possível carregar os detalhes da ferramenta"
    );
    expect(screen.getByRole("button", { name: "Tentar novamente" })).toBeEnabled();
    act(() => {
      setLocalePreference("en");
    });
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't load tool details");
    expect(fetch).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await screen.findByText("Full file body");
    fireEvent.click(toggle);
    expect(screen.queryByText("Full file body")).toBeNull();
    fireEvent.click(toggle);
    expect(screen.getByText("Full file body")).toBeInTheDocument();
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it.each([false, true])(
    "Should copy only the full content of a closed row in the same profile (switch %s)",
    async change => {
      const client = createQueryClient();
      const answer = createDeferred<Response>();
      const writeText = deferredClipboard();
      const fetch = vi.fn(() => answer.promise);
      vi.stubGlobal("fetch", fetch);
      const projected = await projectTool(readFixture().reference);
      const view = render(renderCardScope(client, projected));
      const copy = screen.getByRole("button", { name: "Copy tool details" });
      fireEvent.click(copy);
      expect(copy).toHaveAttribute("aria-busy", "true");
      expect(copy).toBeDisabled();
      expect(queryBody()).toBeNull();
      if (change) view.rerender(renderCardScope(client, projected, { profile: "two" }));
      answer.resolve(detailResponse("complete output"));
      await waitFor(() =>
        expect(copy).toHaveAttribute("data-copy-state", change ? "failed" : "copied")
      );
      expect(fetch).toHaveBeenCalledTimes(1);
      if (change) expect(writeText).not.toHaveBeenCalled();
      else {
        expect(writeText).toHaveBeenCalledTimes(1);
        expect(JSON.parse(writeText.mock.calls[0]![0])).toMatchObject({
          input: { file_path: "README.md" },
          output: { content: "complete output" },
        });
      }
    }
  );

  it.each(["open", "copy"])(
    "Should retain one result across stream batches during and after %s",
    async action => {
      const client = createQueryClient();
      onTestFinished(retainSessionToolDetails(client, "local", "ws", "session"));
      const writeText = deferredClipboard();
      const answer = createDeferred<Response>();
      const fetch = vi.fn(() => answer.promise);
      vi.stubGlobal("fetch", fetch);
      let turn = await projectTool(readFixture().reference);
      const view = render(renderCardScope(client, turn));
      const trigger = queryRoot()!.querySelector<HTMLElement>(
        '[data-slot="tool-call-row-trigger"]'
      )!;
      fireEvent.click(
        action === "open" ? trigger : screen.getByRole("button", { name: "Copy tool details" })
      );
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
      const append = async (index: number, part: Record<string, unknown>) => {
        turn = await patchTurn(turn.data, index, part);
        view.rerender(renderCardScope(client, turn));
      };
      await append(1, { type: "text", text: "Working", state: "streaming" });
      await append(2, { type: "reasoning", text: "Checking", state: "streaming" });
      // The transaction can see a different entry sequence than either client frame.
      answer.resolve(detailResponse("Complete report", 2, 1, 9));
      if (action === "copy") {
        await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
        expect(JSON.parse(writeText.mock.calls[0]![0]).output.content).toBe("Complete report");
        expect(queryBody()).toBeNull();
        fireEvent.click(trigger);
      }
      const body = await screen.findByText("Complete report");
      await append(3, { ...readFixture().reference, toolCallId: "other-call" });
      await append(1, { type: "text", text: " on another file", state: "streaming" });
      expect(screen.getByText("Complete report")).toBe(body);
      expect(screen.queryByRole("alert")).toBeNull();
      expect(retainedResults(client)).toHaveLength(1);
      expect(fetch).toHaveBeenCalledTimes(1);
    }
  );

  it("Should use the entry revision for an older reference without a part revision", async () => {
    const { updated_sequence: _revision, ...details } = readFixture().reference.details as Record<
      string,
      unknown
    >;
    const turn = await projectTool({ ...readFixture().reference, details });
    expect(turn.message.toolRevision?.sequence).toBe(8);
    const fetch = vi.fn(async () =>
      Response.json({
        entry_id: "msg-7",
        epoch: 1,
        generation: 2,
        updated_sequence: 8,
        part: {
          ...readFixture().inline,
          output: { type: "tool_result", raw: { content: "Older report" } },
        },
      })
    );
    vi.stubGlobal("fetch", fetch);
    render(renderCardScope(createQueryClient(), turn));
    fireEvent.click(
      queryRoot()!.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!
    );
    await screen.findByText("Older report");
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it.each([false, true])(
    "Should evict a replaced result immediately (outside viewport %s)",
    async hidden => {
      const client = createQueryClient();
      onTestFinished(retainSessionToolDetails(client, "local", "ws", "session"));
      const answer = createDeferred<Response>();
      const fetch = vi.fn(() => answer.promise).mockResolvedValueOnce(detailResponse("Old report"));
      vi.stubGlobal("fetch", fetch);
      const first = await projectTool(readFixture().reference);
      const open = () =>
        fireEvent.click(
          queryRoot()!.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!
        );
      const view = render(renderCardScope(client, first));
      open();
      await screen.findByText("Old report");
      if (hidden) view.unmount();
      expect(retainedResults(client)).toHaveLength(1);
      const next = await patchTurn(first.data, 0, revisedRead(9));
      const tree = renderCardScope(client, next);
      expect(retainedResults(client)).toHaveLength(0);
      if (hidden) {
        render(tree);
        open();
      } else view.rerender(tree);
      expect(screen.queryByText("Old report")).toBeNull();
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
      answer.resolve(detailResponse("New report", 2, 9, 9));
      await screen.findByText("New report");
      expect(retainedResults(client)).toHaveLength(1);
      expect(fetch).toHaveBeenCalledTimes(2);
    }
  );

  it.each(["part", "call", "inline", "response"])(
    "Should reject a stale copy after a change to the %s",
    async change => {
      const client = createQueryClient();
      const writeText = deferredClipboard();
      const answer = createDeferred<Response>();
      vi.stubGlobal(
        "fetch",
        vi.fn(() => answer.promise)
      );
      const first = await projectTool(readFixture().reference);
      render(renderCardScope(client, first));
      const copy = screen.getByRole("button", { name: "Copy tool details" });
      fireEvent.click(copy);
      // The query cache can receive a frame before React commits a new row.
      if (change !== "response") {
        const part =
          change === "inline"
            ? readFixture().inline
            : change === "call"
              ? { ...readFixture().reference, toolCallId: "other" }
              : revisedRead(9);
        const next = await patchTurn(first.data, 0, part);
        client.setQueryData(sessionKeys.transcript("ws", "session"), next.data);
      }
      answer.resolve(detailResponse("Stale report", 2, change === "response" ? 9 : 1, 9));
      await waitFor(() => expect(copy).toHaveAttribute("data-copy-state", "failed"));
      expect(writeText).not.toHaveBeenCalled();
      expect(retainedResults(client)).toHaveLength(0);
    }
  );

  it.each(["generation", "computer"])(
    "Should ignore an old reply after a change of %s",
    async change => {
      const client = createQueryClient();
      const answer = createDeferred<Response>();
      const generation = change === "generation" ? 3 : 2;
      const fetch = vi
        .fn(() => answer.promise)
        .mockImplementationOnce(() => answer.promise)
        .mockImplementationOnce(async () => detailResponse("current answer", generation));
      vi.stubGlobal("fetch", fetch);
      const first = await projectTool(readFixture().reference);
      const view = render(renderCardScope(client, first));
      fireEvent.click(
        queryRoot()!.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!
      );
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
      const next = await projectTool(readFixture().reference, generation);
      view.rerender(
        renderCardScope(client, next, { computer: change === "computer" ? "cmp_remote" : "local" })
      );
      await screen.findByText("current answer");
      await act(async () => {
        answer.resolve(detailResponse("old answer"));
        await answer.promise;
      });
      expect(screen.queryByText("old answer")).toBeNull();
      expect(screen.getByText("current answer")).toBeInTheDocument();
      expect(fetch).toHaveBeenCalledTimes(2);
    }
  );

  it("Should cache different bodies for equal session, entry and call IDs on two computers", async () => {
    const client = createQueryClient();
    const fetch = vi.fn(async (input: RequestInfo | URL) =>
      detailResponse(
        requestURL(input).pathname.startsWith("/c/cmp_remote/") ? "Remote report" : "Local report"
      )
    );
    vi.stubGlobal("fetch", fetch);
    const projected = await projectTool(readFixture().reference);
    const view = render(
      <>
        {renderCardScope(client, projected)}
        {renderCardScope(client, projected, { computer: "cmp_remote" })}
      </>
    );
    const [local, remote] = within(view.container).getAllByTestId("tool-call-row");
    const toggle = (row: HTMLElement) =>
      fireEvent.click(row.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!);
    toggle(local!);
    await within(local!).findByText("Local report");
    toggle(remote!);
    await within(remote!).findByText("Remote report");
    for (const row of [local!, remote!]) {
      toggle(row);
      toggle(row);
    }
    expect(within(local!).getByTestId("detail-payload")).toHaveTextContent(/^Local report$/);
    expect(within(remote!).getByTestId("detail-payload")).toHaveTextContent(/^Remote report$/);
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  // Use each real page query. The inherited route stays inline even with a capable daemon.
  it.each([
    { source: "an older daemon", inherited: false, capabilities: [] },
    { source: "inherited history", inherited: true, capabilities: ["tool_details.v1"] },
  ])(
    "Should open a large inline result from $source without another request",
    async ({ inherited, capabilities }) => {
      const client = createQueryClient();
      client.setQueryData(runtimeIdentityOptions().queryKey, {
        ...runtimeIdentityFixture,
        capabilities,
      });
      const content = "Report " + "x".repeat(5000) + " complete";
      const part = { ...readFixture().inline, output: { type: "tool_result", raw: { content } } };
      const fetch = vi.fn(async (_input: RequestInfo | URL) =>
        Response.json({
          epoch: 1,
          generation: 2,
          max_sequence: 8,
          limit: 50,
          has_older: false,
          entries: [
            {
              sequence: 8,
              start_sequence: 4,
              message: { id: "msg-7", role: "assistant", parts: [part] },
            },
          ],
        })
      );
      vi.stubGlobal("fetch", fetch);
      const data = inherited
        ? await client.fetchInfiniteQuery(sessionInheritedTranscriptOptions("ws", "session"))
        : await client.fetchInfiniteQuery(sessionTranscriptOptions("ws", "session"));
      expect(fetch).toHaveBeenCalledTimes(1);
      const page = requestURL(fetch.mock.calls[0]![0]);
      expect(page.pathname).toBe(
        "/api/workspaces/ws/sessions/session/transcript" + (inherited ? "/inherited" : "")
      );
      expect(page.searchParams.has("tool_details")).toBe(false);
      expect(page.searchParams.get("tool_images")).toBe("reference");
      fetch.mockClear();

      render(renderCardScope(client, projectedCard(data), { inherited }));
      const toggle = queryRoot()!.querySelector<HTMLElement>(
        '[data-slot="tool-call-row-trigger"]'
      )!;
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      fireEvent.click(toggle);
      expect(screen.getByTestId("detail-payload")).toHaveTextContent(content);
      fireEvent.click(toggle);
      fireEvent.click(toggle);
      expect(screen.getByTestId("detail-payload")).toHaveTextContent(content);
      expect(fetch).not.toHaveBeenCalled();
    }
  );

  it.each(["small", "running", "read"])(
    "Should open a complete %s part without a request",
    async name => {
      const projected = await projectTool(cardFixtures.find(item => item.name === name)!.inline);
      const fetch = vi.fn();
      vi.stubGlobal("fetch", fetch);
      render(renderCardScope(createQueryClient(), projected, { expanded: true }));
      expect(queryBody()).toBeInTheDocument();
      expect(fetch).not.toHaveBeenCalled();
    }
  );
});
