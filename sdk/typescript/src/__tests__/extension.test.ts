import { once } from "node:events";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { PassThrough } from "node:stream";

import { describe, expect, it, vi } from "vitest";

import { Extension } from "../extension.js";
import { ExtensionLifecycle } from "../extension-lifecycle.js";
import { SDK_INPUTS_MIN_COMPOZY_VERSION, SDK_MIN_COMPOZY_VERSION } from "../extension-contract.js";
import { describeInputsFloor } from "../extension-describe.js";
import {
  FORGE_CAPABILITIES_METHOD,
  FORGE_PR_CREATE_METHOD,
  FORGE_STATUS_METHOD,
  registerForgeProvider,
  type ForgeProviderHandlers,
} from "../forge-provider.js";
import {
  CapabilityDeniedError,
  InternalError,
  InvalidParamsError,
  MethodNotFoundError,
  NotInitializedError,
  ShutdownInProgressError,
  ToolExecutionError,
  newToolFailure,
} from "../errors.js";
import { panel, panelBlocks } from "../panel-blocks.js";
import { panelLocale, type PanelSession } from "../session-panel.js";
import { TRANSCRIPT_COMPONENTS_FLOOR } from "../generated/contracts.js";
import { card, text } from "../transcript/index.js";
import { canonicalJSON, schemaDigest } from "../schema-digest.js";
import {
  registerSessionSubscriber,
  SESSION_CHANGED_METHOD,
  type SessionChangedContext,
} from "../session-subscriber.js";
import { TestHarness } from "../testing/harness.js";
import { createMockTransportPair } from "../testing/mock-transport.js";
import { StdioTransport } from "../transport.js";
import type {
  DescribePayload,
  InitializeRequest,
  JSONValue,
  ViewFrame,
  ViewOpenRequest,
} from "../types.js";
import {
  TRANSCRIPT_VIEW_SURFACE,
  VIEW_CLOSE_METHOD,
  VIEW_EVENT_METHOD,
  VIEW_OPEN_METHOD,
  registerViewProvider,
  type ViewProviderHandlers,
} from "../view-provider.js";
import { ViewSessionRegistry } from "../view-session-registry.js";

const DEFAULT_PROFILE_LENS = {
  profile_lens_id: "00000000000000000000000000",
  profile_name: "default",
};

interface SchemaDigestFixture {
  name: string;
  schema: JSONValue;
  canonical: string;
  sha256: string;
}

function initializeFor(extension: Extension): InitializeRequest {
  const methods = extension.getImplementedMethods();
  return {
    protocol_version: "1",
    supported_protocol_versions: ["1"],
    compozy_version: "0.5.0",
    session_nonce: "session-nonce-test",
    extension: {
      name: extension.definition.name,
      version: extension.definition.version,
      source_tier: "user",
    },
    capabilities: {
      provides: extension.definition.capabilities?.provides ?? [],
      granted_permissions: extension.definition.permissions?.requires ?? [],
      granted_resource_kinds: [],
      granted_resource_scopes: [],
    },
    methods: {
      daemon_requests: methods.filter(method => ["health_check", "shutdown"].includes(method)),
      extension_services: methods.filter(method => !["health_check", "shutdown"].includes(method)),
    },
    runtime: {
      health_check_interval_ms: 30_000,
      health_check_timeout_ms: 5_000,
      shutdown_timeout_ms: 10_000,
      default_hook_timeout_ms: 5_000,
      default_view_timeout_ms: 3_000,
    },
  };
}

describe("Extension", () => {
  it("describes and runs one typed hook without starting the RPC server", async () => {
    const input = new PassThrough();
    const output = new PassThrough();
    const setExitCode = vi.fn();
    const ready = vi.fn();
    const extension = new Extension(
      { name: "example", version: "1.0.0", subprocess: { command: "node", args: ["index.js"] } },
      {
        describeProcess: {
          argv: ["node", "index.js", "--hook", "prompt.post_assemble"],
          stdin: input,
          stdout: output,
          setExitCode,
        },
      }
    );
    extension.onReady(ready).hook("prompt.post_assemble", { profile: "finance" }, payload => ({
      prompt: "Hello " + payload.prompt,
    }));
    expect(extension.describe().hook_events).toEqual([
      { event: "prompt.post_assemble", profile: "finance", handler: true },
    ]);
    input.end('{"prompt":"world"}');
    await extension.start();
    expect(output.read().toString()).toBe('{"prompt":"Hello world"}\n');
    expect(ready).not.toHaveBeenCalled();
    expect(setExitCode).toHaveBeenCalledWith(0);
  });

  it("rejects an unknown one-shot hook before reading stdin", async () => {
    const extension = new Extension(
      { name: "example", version: "1.0.0" },
      {
        describeProcess: {
          argv: ["node", "index.js", "--hook", "unknown"],
          stdout: new PassThrough(),
          setExitCode: vi.fn(),
        },
      }
    );
    await expect(extension.start()).rejects.toThrow("No hook handler");
  });

  it("selects version 1 when a newer host still advertises it", async () => {
    const pair = createMockTransportPair();
    const extension = new Extension(
      { name: "sample", version: "1.0.0" },
      { transport: pair.extension }
    );
    const started = extension.start();
    const request = { ...initializeFor(extension), protocol_version: "2" };
    await expect(
      pair.host.call("initialize", { ...request, supported_protocol_versions: ["2"] })
    ).rejects.toMatchObject({
      data: { reason: "unsupported_protocol_version", supported_protocol_versions: ["1"] },
    });
    await expect(
      pair.host.call("initialize", { ...request, supported_protocol_versions: ["2", "1"] })
    ).resolves.toMatchObject({ protocol_version: "1" });
    await started;
  });

  it("start performs initialize handshake first", async () => {
    const pair = createMockTransportPair();
    const extension = new Extension(
      {
        name: "test-ext",
        version: "0.1.0",
        resources: {
          cmd_palette: {
            views: [{ id: "browser", title: "Notes", kind: "list", program: true }],
          },
        },
      },
      { transport: pair.extension }
    );

    const startPromise = extension.start();

    await expect(pair.host.call("health_check", {})).rejects.toBeInstanceOf(NotInitializedError);
    await expect(pair.host.call("initialize", initializeFor(extension))).resolves.toMatchObject({
      protocol_version: "1",
      cmd_palette_views: ["browser"],
    });
    await expect(startPromise).resolves.toBeDefined();
  });

  it("delivers a session change notification without inventing a request ID or writing a response", async () => {
    const input = new PassThrough();
    const output = new PassThrough();
    const transport = new StdioTransport({ input, output });
    const write = vi.fn();
    output.on("data", write);
    const extension = new Extension({ name: "subscriber", version: "0.1.0" }, { transport });
    const params = {
      session_id: "sess-1",
      stopped_by: "human",
      stop_seq: 1,
      turn: { id: "turn-1", state: "completed" },
    };
    const delivered = new Promise<{ context: SessionChangedContext; notification: unknown }>(
      resolve => {
        registerSessionSubscriber(extension, (context, notification) => {
          resolve({ context, notification });
        });
      }
    );

    try {
      const ready = extension.start();
      const initialized = once(output, "data");
      input.write(
        `${JSON.stringify({
          jsonrpc: "2.0",
          id: 1,
          method: "initialize",
          params: initializeFor(extension),
        })}\n`
      );
      await Promise.all([ready, initialized]);
      input.write(
        `${JSON.stringify({ jsonrpc: "2.0", method: SESSION_CHANGED_METHOD, params })}\n`
      );

      const { context, notification } = await delivered;
      expect(notification).toEqual(params);
      expect(context.request).toMatchObject({ method: SESSION_CHANGED_METHOD });
      expect(context).not.toHaveProperty("requestId");
      expect(write).toHaveBeenCalledTimes(1);
    } finally {
      await transport.close();
    }
  });

  it("handle routes inbound requests to the correct handler", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "router",
      version: "0.1.0",
    });

    extension.handle("custom/store", async (_ctx, params: { key: string }) => ({
      stored: params.key,
    }));
    await harness.loadExtension(extension);

    await expect(harness.call("custom/store", { key: "alpha" })).resolves.toEqual({
      stored: "alpha",
    });
  });

  it("returns method not found when no handler is registered", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "missing",
      version: "0.1.0",
    });

    await harness.loadExtension(extension);
    await expect(harness.call("custom/store", { key: "x" })).rejects.toBeInstanceOf(
      MethodNotFoundError
    );
  });

  it("onReady fires after successful handshake", async () => {
    const ready = vi.fn(async () => {});
    const harness = new TestHarness();
    const extension = new Extension({
      name: "ready",
      version: "0.1.0",
    });

    extension.onReady(ready);
    await harness.loadExtension(extension);

    expect(ready).toHaveBeenCalledTimes(1);
  });

  it("starts every ready callback and resolves start while the first waits for shutdown", async () => {
    const harness = new TestHarness();
    const extension = new Extension(
      { name: "background", version: "1.0.0" },
      { readyMode: "background" }
    );
    const nested = vi.fn();
    const second = vi.fn();
    const drained = vi.fn();
    extension.onReady(async (_host, _session, { signal }) => {
      extension.onReady(nested);
      await once(signal, "abort");
      drained();
    });
    extension.onReady(second);

    await harness.loadExtension(extension);
    expect(second).toHaveBeenCalledTimes(1);
    expect(drained).not.toHaveBeenCalled();

    await harness.call("shutdown", { reason: "disable", deadline_ms: 1000 });
    expect(nested).toHaveBeenCalledTimes(1);
    expect(drained).toHaveBeenCalledTimes(1);
  });

  it("leaves the host time to observe exit even after a full shutdown drain", async () => {
    vi.useFakeTimers({ toFake: ["performance", "setTimeout", "clearTimeout"] });
    const exit = vi.spyOn(process, "exit").mockImplementation(() => {
      throw new Error("process exit");
    });
    try {
      const lifecycle = new ExtensionLifecycle({});
      lifecycle.onClose(() => new Promise<void>(() => undefined));
      const closed = lifecycle.close(500);
      await vi.advanceTimersByTimeAsync(400);
      await closed;
      lifecycle.exitIfBusy();
      expect(exit).not.toHaveBeenCalled();
      expect(() => vi.advanceTimersByTime(99)).toThrow("process exit");
      expect(exit).toHaveBeenCalledTimes(1);
    } finally {
      exit.mockRestore();
      vi.useRealTimers();
    }
  });

  it("rejects initialize when required grants are missing", async () => {
    const pair = createMockTransportPair();
    const extension = new Extension(
      {
        name: "denied",
        version: "0.1.0",
        permissions: { requires: ["sessions/list"] },
      },
      { transport: pair.extension }
    );

    void extension.start();
    await expect(
      pair.host.call("initialize", {
        ...initializeFor(extension),
        capabilities: {
          provides: [],
          granted_permissions: [],
          granted_resource_kinds: [],
          granted_resource_scopes: [],
        },
      })
    ).rejects.toBeInstanceOf(CapabilityDeniedError);
  });

  it("serves default health checks", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "tools",
      version: "0.1.0",
    });

    await harness.loadExtension(extension, {
      daemonRequests: ["health_check", "shutdown"],
    });
    await expect(harness.call("health_check", {})).resolves.toMatchObject({ healthy: true });
  });

  it("captures session nonce and resource grants during initialize", async () => {
    const ready = vi.fn();
    const harness = new TestHarness();
    const extension = new Extension({
      name: "resource-ext",
      version: "0.1.0",
    });

    extension.onReady((_host, session) => {
      ready({
        session_nonce: session.initializeRequest.session_nonce,
        granted_resource_kinds: session.initializeRequest.capabilities.granted_resource_kinds,
        granted_resource_scopes: session.initializeRequest.capabilities.granted_resource_scopes,
      });
    });

    await harness.loadExtension(extension, {
      sessionNonce: "nonce-resource",
      grantedResourceKinds: ["tool", "skill"],
      grantedResourceScopes: ["workspace"],
    });

    expect(ready).toHaveBeenCalledWith({
      session_nonce: "nonce-resource",
      granted_resource_kinds: ["tool", "skill"],
      granted_resource_scopes: ["workspace"],
    });
  });

  it("aborts ready work and closes once on EOF without a shutdown frame", async () => {
    const input = new PassThrough();
    const transport = new StdioTransport({ input, output: new PassThrough() });
    const stderr = new PassThrough();
    const extension = new Extension({ name: "eof", version: "1.0.0" }, { transport, stderr });
    const aborted = vi.fn();
    const closed = new Promise<void>(resolve => {
      extension.onClose(() => resolve());
    });
    extension.onReady((_host, _session, { signal }) => {
      signal.addEventListener("abort", aborted);
    });
    const started = extension.start();
    input.write(
      JSON.stringify({
        jsonrpc: "2.0",
        id: 1,
        method: "initialize",
        params: initializeFor(extension),
      }) + "\n"
    );
    await started;
    input.end();
    await closed;
    expect(aborted).toHaveBeenCalledTimes(1);
    expect(stderr.readableLength).toBe(0);
  });

  it("drains existing requests before acknowledging shutdown", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "example", version: "1.0.0" });
    let finish!: () => void;
    const pending = new Promise<void>(resolve => {
      finish = resolve;
    });
    const order: string[] = [];
    extension.handle("work", async () => {
      await pending;
      return "completed";
    });
    await harness.loadExtension(extension);
    const work = harness.call("work", {}).then(result => {
      order.push(String(result));
    });
    const stop = harness.call("shutdown", { reason: "disable", deadline_ms: 1000 }).then(() => {
      order.push("closed");
    });
    finish();
    await Promise.all([work, stop]);
    expect(order).toEqual(["completed", "closed"]);
  });

  it("rejects new work after shutdown begins", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "shutdown",
      version: "0.1.0",
    });

    const closed = vi.fn();
    let signal: AbortSignal | undefined;
    extension
      .onReady((_host, _session, lifecycle) => {
        signal = lifecycle.signal;
      })
      .onClose(closed);
    await harness.loadExtension(extension);
    expect(signal?.aborted).toBe(false);
    await expect(harness.call("shutdown", { reason: "test", deadline_ms: 1000 })).resolves.toEqual({
      acknowledged: true,
    });
    expect(signal?.aborted).toBe(true);
    expect(closed).toHaveBeenCalledTimes(1);
    await expect(harness.call("health_check", {})).rejects.toBeInstanceOf(ShutdownInProgressError);
  });

  it("preserves approval metadata in describe and provide_tools", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "billing",
      version: "0.1.0",
      subprocess: { command: "./bin" },
    });
    const memo = { path: "/memo", label: "Memo", kind: "text" };
    const approval = { payment: true, editable: [memo], idempotency_key: "/request_id" };
    const expected = structuredClone(approval);
    extension.tool(
      "pay",
      {
        approval,
        readOnly: true,
        risk: "read",
        inputSchema: {
          type: "object",
          properties: { memo: { type: "string" }, request_id: { type: "string" } },
        },
      },
      () => "ok"
    );
    memo.path = "/changed";
    const described = extension.describe().tools?.[0];
    expect(described).toMatchObject({ approval: expected, read_only: false, risk: "mutating" });
    const field = described?.approval?.editable?.[0];
    if (!field) throw new Error("Missing editable field.");
    field.path = "/other";
    await harness.loadExtension(extension);
    await expect(harness.call("provide_tools", {})).resolves.toMatchObject({
      tools: [{ approval: expected, read_only: false, risk: "mutating" }],
    });
  });

  it("registers executable tools and preserves trusted invocation context", async () => {
    const harness = new TestHarness();
    const clarify = vi.fn(async () => ({ text: "ship it", fallback: false }));
    harness.mockHostAPI("clarify/ask", clarify);
    const extension = new Extension({
      name: "linear",
      version: "0.1.0",
      permissions: { requires: ["clarify/ask"] },
    });

    extension.tool<{ query: string }>(
      "search",
      {
        readOnly: true,
        inputSchema: {
          required: ["query"],
          type: "object",
          properties: {
            query: { type: "string" },
          },
        },
      },
      async ({ input, trustedWorkspace, invocationId, caller, askClarification }) => {
        expect(trustedWorkspace).toEqual({ id: "workspace-1", root: "/workspace/one" });
        expect(invocationId).toBe("invocation-1");
        expect(caller).toEqual({ kind: "agent_session", session_id: "session-1" });
        const answer = await askClarification({
          question: "Deploy?",
          description: "Deployment target",
          recommended: 0,
          choice_descriptions: ["Proceed", "Stop"],
          choices: ["yes", "no"],
        });
        return {
          content: [{ type: "text", text: `found ${input.query}: ${answer.text}` }],
          truncated: false,
          bytes: 0,
          duration_ms: 0,
        };
      }
    );

    await harness.loadExtension(extension);

    expect(extension.definition.capabilities?.provides).toContain("tool.provider");
    expect(harness.getLastInitializeResponse()?.implemented_methods).toEqual(
      expect.arrayContaining(["provide_tools", "tools/call"])
    );

    await expect(harness.call("provide_tools", {})).resolves.toEqual({
      tools: [
        {
          id: "ext__linear__search",
          handler: "search",
          input_schema: {
            required: ["query"],
            type: "object",
            properties: {
              query: { type: "string" },
            },
          },
          input_schema_digest: "1dc63095e8672403bbe40fa26719d175e695c0167f6daad6b9655f6506491f01",
          read_only: true,
          requires_interaction: false,
          risk: "read",
          capabilities: [],
        },
      ],
    });

    await expect(
      harness.call("tools/call", {
        tool_id: "ext__linear__search",
        handler: "search",
        session_id: "session-1",
        invocation_id: "invocation-1",
        caller: { kind: "agent_session", session_id: "session-1" },
        trusted_workspace: { id: "workspace-1", root: "/workspace/one" },
        input: { query: "alpha" },
      })
    ).resolves.toEqual({
      result: {
        content: [{ type: "text", text: "found alpha: ship it" }],
        truncated: false,
        bytes: 0,
        duration_ms: 0,
      },
    });
    expect(clarify).toHaveBeenCalledWith({
      invocation_id: "invocation-1",
      question: "Deploy?",
      description: "Deployment target",
      recommended: 0,
      choice_descriptions: ["Proceed", "Stop"],
      choices: ["yes", "no"],
    });
  });

  it("prints a deterministic describe payload and exits without transport startup", async () => {
    const harness = new TestHarness();
    const extension = new Extension(
      {
        name: "describe-fixture",
        version: "0.1.0",
        description: "Describe fixture",
        subprocess: { command: "node", args: ["index.js"] },
        permissions: { requires: ["sessions/list"] },
        profiles: [
          {
            name: " finance ",
            color: " #d6a647 ",
            defaults: { agent: " analyst " },
            credentials: [{ provider: " openai ", slot: " api_key " }],
          },
        ],
        resources: {
          skills: [
            { path: " skills/zeta ", profile: " finance " },
            { path: "skills/alpha" },
            { path: "skills/zeta", profile: "finance" },
          ],
          loops: [{ path: " loops/zeta " }, { path: "loops/alpha" }, { path: "loops/zeta" }],
          agents: [{ path: " agents/zeta " }, { path: "agents/alpha" }, { path: "agents/zeta" }],
          automation: [
            { path: " automation/zeta " },
            { path: "automation/alpha" },
            { path: "automation/zeta" },
          ],
          layouts: [
            { path: " layouts/zeta " },
            { path: "layouts/alpha" },
            { path: "layouts/zeta" },
          ],
          cmd_palette: {
            commands: [
              {
                id: "search",
                title: "Search reviews",
                icon: "search",
                action: { kind: "tool", tool: "search" },
                default_shortcut: "alt+shift+KeyS",
              },
            ],
            views: [{ id: "browser", title: "Notes", kind: "list", program: true }],
          },
        },
        supported_hook_events: [{ event: "prompt.post_assemble", profile: "finance" }],
      },
      { describeProcess: harness.captureDescribeProcess() }
    );
    extension.hook("prompt.post_assemble", { profile: "finance" }, () => ({}));
    extension.tool<{ query: string }>(
      "search",
      {
        profile: "finance",
        description: "Search extension data",
        readOnly: true,
        requiresInteraction: true,
        inputSchema: {
          type: "object",
          required: ["query"],
          properties: { query: { type: "string" } },
        },
        command: {
          verb: "review/search",
          summary: "Search reviews",
          flags: { query: "query" },
        },
      },
      async () => ({ content: [], truncated: false, bytes: 0, duration_ms: 0 })
    );
    extension.commandGroup("review", "Review commands");
    extension.watchSource("reviews", {}, async () => ({
      ready: false,
      event_key: "reviews:describe",
    }));

    await expect(extension.start()).resolves.toBeDefined();
    const result = harness.getDescribeResult();
    expect(result.exitCode).toBe(0);
    expect(result.stdout.trim().split("\n")).toHaveLength(1);
    const payload = JSON.parse(result.stdout) as DescribePayload;
    expect(payload.resources).toEqual({
      skills: [{ path: "skills/alpha" }, { path: "skills/zeta", profile: "finance" }],
      loops: [{ path: "loops/alpha" }, { path: "loops/zeta" }],
      agents: [{ path: "agents/alpha" }, { path: "agents/zeta" }],
      automation: [{ path: "automation/alpha" }, { path: "automation/zeta" }],
      layouts: [{ path: "layouts/alpha" }, { path: "layouts/zeta" }],
      cmd_palette: {
        commands: [
          {
            id: "search",
            title: "Search reviews",
            icon: "search",
            action: { kind: "tool", tool: "search" },
            default_shortcut: "alt+shift+KeyS",
          },
        ],
        views: [{ id: "browser", title: "Notes", kind: "list", program: true }],
      },
    });
    expect(payload.cmd_palette_views).toEqual(["browser"]);
    expect(payload).toMatchObject({
      name: "describe-fixture",
      version: "0.1.0",
      description: "Describe fixture",
      provides: ["loop.watch_source", "tool.provider"],
      permissions: ["sessions/list"],
      profiles: [
        {
          name: "finance",
          color: "#d6a647",
          defaults: { agent: "analyst" },
          credentials: [{ provider: "openai", slot: "api_key" }],
        },
      ],
      subprocess: { command: "node", args: ["index.js"] },
      tools: [
        {
          profile: "finance",
          id: "ext__describe_fixture__search",
          handler: "search",
          description: "Search extension data",
          input_schema: {
            type: "object",
            required: ["query"],
            properties: { query: { type: "string" } },
          },
          input_schema_digest: schemaDigest({
            type: "object",
            required: ["query"],
            properties: { query: { type: "string" } },
          }),
          requires_interaction: true,
          command: {
            verb: "review/search",
            summary: "Search reviews",
            flags: { query: "query" },
          },
        },
      ],
      command_groups: [{ path: "review", summary: "Review commands" }],
      hook_events: [{ event: "prompt.post_assemble", profile: "finance", handler: true }],
      watch_source_kinds: ["reviews"],
      sdk: {
        name: "@compozy/extension-sdk",
        protocol_version: "1",
        min_compozy_version: "0.3.0-beta.1",
      },
    });
  });

  it("rejects model source initialize when generated required methods are missing", async () => {
    const pair = createMockTransportPair();
    const extension = new Extension(
      {
        name: "incomplete-model-source",
        version: "0.1.0",
        capabilities: { provides: ["model.source"] },
      },
      { transport: pair.extension }
    );

    void extension.start();
    await expect(pair.host.call("initialize", initializeFor(extension))).rejects.toMatchObject({
      constructor: InternalError,
      data: { error: expect.stringContaining("models/list") },
    });
  });

  it("describes normalized inputs and raises the compatibility floor", () => {
    const extension = new Extension({
      name: "acme-tool",
      version: "1.2.0",
      requires_env: ["ACME_TOKEN", "ACME_REGION"],
      inputs: [
        {
          id: " api_token ",
          prompt: " API token for Acme ",
          type: "secret",
          required: true,
          binding: { type: "env", name: " ACME_TOKEN " },
        },
        {
          id: "region",
          prompt: "Acme region",
          type: "identifier",
          required: false,
          binding: { type: "env", name: "ACME_REGION" },
          default: "us_east",
        },
      ],
      subprocess: { command: "node", args: ["index.js"] },
    });
    const payload = extension.describe();
    expect(payload.inputs).toEqual([
      {
        id: "api_token",
        prompt: "API token for Acme",
        type: "secret",
        required: true,
        binding: { type: "env", name: "ACME_TOKEN" },
      },
      {
        id: "region",
        prompt: "Acme region",
        type: "identifier",
        required: false,
        binding: { type: "env", name: "ACME_REGION" },
        default: "us_east",
      },
    ]);
    expect(payload.inputs?.[0]).not.toHaveProperty("default");
    expect(payload.sdk.min_compozy_version).toBe(SDK_INPUTS_MIN_COMPOZY_VERSION);
  });

  it("omits empty inputs and keeps the base compatibility floor", () => {
    const extension = new Extension({
      name: "acme-tool",
      version: "1.2.0",
      inputs: [],
      subprocess: { command: "node", args: ["index.js"] },
    });
    const payload = extension.describe();
    expect(payload).not.toHaveProperty("inputs");
    expect(payload.sdk.min_compozy_version).toBe(SDK_MIN_COMPOZY_VERSION);
  });

  it("raises the floor for inputs without replacing a higher floor", () => {
    expect(describeInputsFloor("0.9.0", true)).toBe("0.9.0");
    expect(describeInputsFloor("0.3.0-beta.1", true)).toBe(SDK_INPUTS_MIN_COMPOZY_VERSION);
    expect(describeInputsFloor("0.3.0-beta.1", false)).toBe("0.3.0-beta.1");
    expect(describeInputsFloor(`${SDK_INPUTS_MIN_COMPOZY_VERSION}-rc.1`, true)).toBe(
      SDK_INPUTS_MIN_COMPOZY_VERSION
    );
    expect(describeInputsFloor("0.7.10+build.1", true)).toBe("0.7.10+build.1");
  });

  it("describes and polls heartbeat sources", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "heartbeat-fixture",
      version: "0.1.0",
      subprocess: { command: "node", args: ["index.js"] },
    });
    extension.heartbeatSource(
      "issues",
      { title: "Issues", params_schema: { type: "object" } },
      req => ({ items: [{ key: "1", title: req.source_id }], state: req.state })
    );
    expect(extension.describe().heartbeat_source_kinds).toEqual([
      { kind: "issues", title: "Issues", params_schema: { type: "object" } },
    ]);
    expect(() => extension.handle("heartbeat/source_poll", () => ({ items: [] }))).toThrow(
      "reserved"
    );
    await harness.loadExtension(extension);
    expect(harness.getLastInitializeResponse()?.heartbeat_source_kinds).toEqual([
      { kind: "issues", title: "Issues", params_schema: { type: "object" } },
    ]);
    await expect(
      harness.call("heartbeat/source_poll", {
        kind: "issues",
        source_id: "incoming",
        state: { cursor: 1 },
      })
    ).resolves.toEqual({ items: [{ key: "1", title: "incoming" }], state: { cursor: 1 } });
  });

  it("leaves method registration open after an invalid heartbeat source", () => {
    const extension = new Extension({
      name: "heartbeat-fixture",
      version: "1.0.0",
      subprocess: { command: "fixture" },
    });
    expect(() =>
      extension.heartbeatSource("bad/kind", { title: "Invalid" }, () => ({ items: [] }))
    ).toThrow();
    expect(extension.describe().heartbeat_source_kinds).toEqual([]);
    expect(() => extension.handle("heartbeat/source_poll", () => ({ items: [] }))).not.toThrow();
  });

  it("registers watch sources and serves watch/poll", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "review-watcher",
      version: "0.1.0",
    });

    extension.watchSource<{ kind: string; query: string }>(
      "reviews",
      {},
      async ({ spec, expectedStateDigest }) => ({
        ready: spec.query === "open",
        event_key: "reviews:r1",
        state_digest: expectedStateDigest === "sha256:previous" ? "sha256:next" : "sha256:first",
        payload: { review: "r1" },
        settled_at: "2026-07-05T12:00:00.000Z",
      })
    );

    await harness.loadExtension(extension);

    expect(extension.definition.capabilities?.provides).toContain("loop.watch_source");
    expect(harness.getLastInitializeResponse()?.implemented_methods).toEqual(
      expect.arrayContaining(["watch/poll"])
    );
    expect(harness.getLastInitializeResponse()?.watch_source_kinds).toEqual(["reviews"]);

    await expect(
      harness.call("watch/poll", {
        spec: { kind: "reviews", query: "open" },
        expected_state_digest: "sha256:previous",
      })
    ).resolves.toEqual({
      ready: true,
      event_key: "reviews:r1",
      state_digest: "sha256:next",
      payload: { review: "r1" },
      settled_at: "2026-07-05T12:00:00.000Z",
    });
  });

  it("registers and serves a forge provider", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "forge", version: "0.1.0" });
    registerForgeProvider(extension, forgeHandlers());
    await harness.loadExtension(extension);

    expect(extension.definition.capabilities?.provides).toContain("forge.provider");
    expect(harness.getLastInitializeResponse()?.implemented_methods).toEqual(
      expect.arrayContaining([
        FORGE_CAPABILITIES_METHOD,
        FORGE_STATUS_METHOD,
        FORGE_PR_CREATE_METHOD,
      ])
    );
    await expect(
      harness.call(FORGE_CAPABILITIES_METHOD, {
        remote_urls: ["https://github.com/acme/repo.git"],
      })
    ).resolves.toMatchObject({ served: true, provider: "test" });
    await expect(
      harness.call(FORGE_STATUS_METHOD, {
        remote_urls: ["https://github.com/acme/repo.git"],
        branch: "feature/exit",
      })
    ).resolves.toMatchObject({ provider: "test", pr_number: 7 });
    await expect(
      harness.call(FORGE_PR_CREATE_METHOD, {
        remote_urls: ["https://github.com/acme/repo.git"],
        head: "feature/exit",
        base: "main",
        title: "Exit",
      })
    ).resolves.toMatchObject({ status: "created", number: 8 });
  });

  it("owns view sessions, admits increasing generations, and closes idempotently", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "view-provider", version: "0.1.0" });
    const registry = new ViewSessionRegistry();
    const close = vi.fn<ViewProviderHandlers["close"]>();
    const signals: AbortSignal[] = [];
    registerViewProvider(
      extension,
      {
        open: (context, request) => {
          signals.push(context.signal);
          return viewFrame(request.view_session, "r1", 0);
        },
        event: (context, request) => {
          signals.push(context.signal);
          return viewFrame(request.view_session, `r${request.generation + 1}`, request.generation);
        },
        close,
      },
      { registry }
    );
    await harness.loadExtension(extension);

    await expect(
      harness.call(VIEW_OPEN_METHOD, {
        view_session: "vs_invalid",
        view: "notes.browser",
        workspace: "ws_1",
        client: "client_1",
      })
    ).rejects.toBeInstanceOf(InvalidParamsError);
    await expect(
      harness.call(VIEW_OPEN_METHOD, {
        view_session: "vs_1",
        view: "notes.browser",
        profile_lens: DEFAULT_PROFILE_LENS,
        workspace: "ws_1",
        client: "client_1",
      })
    ).resolves.toMatchObject({ view_session: "vs_1", generation: 0 });
    expect(registry.size).toBe(1);
    await expect(
      harness.call(VIEW_EVENT_METHOD, {
        view_session: "vs_1",
        handler: "search",
        revision: "r1",
        seq: 1,
        generation: 1,
      })
    ).resolves.toMatchObject({ revision: "r2", generation: 1 });
    await expect(
      harness.call(VIEW_EVENT_METHOD, {
        view_session: "vs_1",
        handler: "search",
        revision: "r2",
        seq: 2,
        generation: 1,
      })
    ).rejects.toBeInstanceOf(InvalidParamsError);
    await expect(
      harness.call(VIEW_EVENT_METHOD, {
        view_session: "vs_foreign",
        handler: "search",
        revision: "r1",
        seq: 1,
        generation: 1,
      })
    ).rejects.toBeInstanceOf(InvalidParamsError);

    await expect(harness.call(VIEW_CLOSE_METHOD, { view_session: "vs_1" })).rejects.toBeInstanceOf(
      InvalidParamsError
    );
    await expect(
      harness.call(VIEW_CLOSE_METHOD, {
        view_session: "vs_1",
        profile_lens: DEFAULT_PROFILE_LENS,
      })
    ).resolves.toEqual({});
    await expect(
      harness.call(VIEW_CLOSE_METHOD, {
        view_session: "vs_1",
        profile_lens: DEFAULT_PROFILE_LENS,
      })
    ).resolves.toEqual({});
    expect(close).toHaveBeenCalledTimes(1);
    expect(close).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ profile_lens: DEFAULT_PROFILE_LENS })
    );
    expect(registry.size).toBe(0);
    expect(signals).toHaveLength(2);
    expect(signals.every(signal => signal instanceof AbortSignal)).toBe(true);
  });

  it("routes session panels alongside palette views and fences provider updates by revision", async () => {
    const harness = new TestHarness();
    const publish = vi
      .fn<(params: unknown) => Promise<object>>()
      .mockRejectedValueOnce(new Error("frame rejected"))
      .mockResolvedValue({});
    harness.mockHostAPI("view/patch", publish);
    const declaration = {
      id: "activity",
      title: "Activity",
      icon: "activity",
      program: true,
      activation: { annotation: { namespace: "activity", kinds: ["lead"] } },
      source: { tool: "ext__activity__panel_read" },
    };
    const extension = new Extension({
      name: "activity",
      version: "0.1.0",
      subprocess: { command: "node", args: ["index.js"] },
      resources: { session_panels: [declaration] },
      permissions: { requires: ["view/patch"] },
    });
    const handle: { updates?: PanelSession } = {};
    extension.sessionPanel("activity", {
      open: request => {
        handle.updates = request.updates;
        expect(panelLocale(request.host)).toBe("pt-BR");
        expect(panelLocale({ ...request.host, capabilities: [] })).toBe("en");
        return panel(panelBlocks.header({ title: request.session.id }));
      },
      event: async event => {
        expect(event.name).toBe("range");
        await event.updates.replaceRange("activity", { first: 5, last: 8 }, [{ key: "entry" }]);
      },
    });
    registerViewProvider(extension, {
      open: (_context, request) => viewFrame(request.view_session, "palette-revision", 0),
      event: () => undefined,
      close: () => undefined,
    });
    expect(extension.describe().resources?.session_panels).toEqual([declaration]);
    await harness.loadExtension(extension);

    const common = { workspace: "ws_1", client: "client_1", profile_lens: DEFAULT_PROFILE_LENS };
    await expect(
      harness.call(VIEW_OPEN_METHOD, {
        ...common,
        view: "activity.browser",
        view_session: "vs_palette",
      })
    ).resolves.toMatchObject({ revision: "palette-revision" });
    await expect(
      harness.call(VIEW_OPEN_METHOD, {
        ...common,
        view: "ext.activity.activity",
        view_session: "vs_panel",
        session: {
          id: "sess_actual",
          workspace: "ws_1",
          profile_id: DEFAULT_PROFILE_LENS.profile_lens_id,
          annotation: {
            namespace: "activity",
            key: "one",
            kind: "lead",
            name: "lead",
            fold: false,
          },
        },
        host: {
          protocol_version: 1,
          blocks: ["header"],
          capabilities: ["collection", "locale:pt-BR"],
        },
        args: { session: "sess_untrusted" },
      })
    ).resolves.toMatchObject({
      revision: "1",
      payload: { panel: { header: { type: "header", title: "sess_actual" } } },
    });

    const { updates } = handle;
    if (!updates) {
      throw new Error("open did not supply a panel update handle");
    }
    const op = { op: "replace", path: "/header/title", value: "Updated" };
    await expect(updates.patch(op)).rejects.toThrow("frame rejected");
    await updates.patch(op);
    expect(publish).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        revision: "2",
        patch: { view_id: "ext.activity.activity", from: "1", to: "2", ops: [op] },
      })
    );
    await harness.call(VIEW_EVENT_METHOD, {
      view_session: "vs_panel",
      handler: "range",
      revision: "2",
      seq: 3,
      generation: 1,
    });
    expect(publish).toHaveBeenNthCalledWith(
      3,
      expect.objectContaining({
        revision: "3",
        generation: 1,
        in_reply_to: 3,
        collection: {
          from: "2",
          block: "activity",
          op: "replace_range",
          first_seq: 5,
          last_seq: 8,
          items: [{ key: "entry" }],
        },
      })
    );
    await harness.call(VIEW_CLOSE_METHOD, {
      view_session: "vs_panel",
      profile_lens: DEFAULT_PROFILE_LENS,
    });
    await expect(updates.patch(op)).rejects.toThrow("open view");
    expect(publish).toHaveBeenCalledTimes(3);
  });

  it("rolls back view sessions when open fails", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "view-open-failure", version: "0.1.0" });
    const registry = new ViewSessionRegistry();
    registerViewProvider(
      extension,
      {
        open: () => {
          throw new Error("open failed");
        },
        event: () => undefined,
        close: () => undefined,
      },
      { registry }
    );
    await harness.loadExtension(extension);

    await expect(
      harness.call(VIEW_OPEN_METHOD, {
        view_session: "vs_failed",
        view: "notes.browser",
        profile_lens: DEFAULT_PROFILE_LENS,
        workspace: "ws_1",
        client: "client_1",
      })
    ).rejects.toThrow("open failed");
    expect(registry.size).toBe(0);
  });

  it("passes client capabilities to the provider and accepts collection frames", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "collection-view", version: "0.1.0" });
    const open = vi.fn<ViewProviderHandlers["open"]>((_context, request) =>
      viewFrame(request.view_session, "r1", 0)
    );
    registerViewProvider(extension, {
      open,
      event: (_context, request) => ({
        view_session: request.view_session,
        revision: "r2",
        generation: request.generation,
        collection: { block: "notes", from: "r1", op: "append", items: [{ id: "note-2" }] },
        handlers: ["range"],
      }),
      close: () => undefined,
    });
    await harness.loadExtension(extension);

    const capabilities = ["resync", "collection"];
    await harness.call(VIEW_OPEN_METHOD, {
      view_session: "vs_1",
      view: "notes.browser",
      profile_lens: DEFAULT_PROFILE_LENS,
      workspace: "ws_1",
      client: "client_1",
      capabilities,
    });
    expect(open).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ capabilities }));
    await expect(
      harness.call(VIEW_EVENT_METHOD, {
        view_session: "vs_1",
        handler: "range",
        revision: "r1",
        seq: 1,
        generation: 1,
      })
    ).resolves.toMatchObject({
      revision: "r2",
      collection: { block: "notes", from: "r1", op: "append", items: [{ id: "note-2" }] },
    });
  });

  it("opens a live transcript component without a palette client or workspace", async () => {
    const harness = new TestHarness();
    const extension = new Extension({ name: "live-card", version: "0.1.0" });
    const opened: ViewOpenRequest[] = [];
    registerViewProvider(extension, {
      open: (_context, request) => {
        opened.push(request);
        return {
          view_session: request.view_session,
          revision: "vr_1",
          generation: 0,
          block: { block: "v1", root: { type: "text", props: { content: "Run 1" } } },
          handlers: [],
        };
      },
      event: () => undefined,
      close: () => undefined,
    });
    await harness.loadExtension(extension);
    const transcriptOpen = {
      view_session: "vs_live",
      view: "ci_run",
      profile_lens: DEFAULT_PROFILE_LENS,
      workspace: "",
      client: "",
      surface: TRANSCRIPT_VIEW_SURFACE,
      component: "ci_run",
      props: { run_id: "42" },
      block_id: "cb_1",
      session_id: "sess_1",
    };

    await expect(harness.call(VIEW_OPEN_METHOD, transcriptOpen)).resolves.toMatchObject({
      block: { block: "v1" },
    });
    expect(opened[0]).toMatchObject({
      workspace: "",
      client: "",
      surface: "transcript",
      component: "ci_run",
      props: { run_id: "42" },
      block_id: "cb_1",
      session_id: "sess_1",
    });
    await expect(
      harness.call(VIEW_OPEN_METHOD, { ...transcriptOpen, view_session: "vs_2", block_id: "" })
    ).rejects.toBeInstanceOf(InvalidParamsError);
    await expect(
      harness.call(VIEW_OPEN_METHOD, { ...transcriptOpen, view_session: "vs_3", surface: "" })
    ).rejects.toBeInstanceOf(InvalidParamsError);
  });

  it("keeps forge provider registration atomic across collisions", () => {
    const extension = new Extension({ name: "forge-collision", version: "0.1.0" });
    extension.handle(FORGE_STATUS_METHOD, () => ({ provider: "existing" }));

    expect(() => registerForgeProvider(extension, forgeHandlers())).toThrow(
      "forge/status is already registered"
    );
    expect(extension.definition.capabilities?.provides ?? []).not.toContain("forge.provider");
    expect(() => extension.handle(FORGE_CAPABILITIES_METHOD, () => ({}))).not.toThrow();
    expect(() => extension.handle(FORGE_PR_CREATE_METHOD, () => ({}))).not.toThrow();
  });

  it("rejects duplicate and every post-start registration surface", async () => {
    const duplicate = new Extension({ name: "forge-duplicate", version: "0.1.0" });
    registerForgeProvider(duplicate, forgeHandlers());
    expect(() => registerForgeProvider(duplicate, forgeHandlers())).toThrow(
      "forge/capabilities is already registered"
    );

    const pair = createMockTransportPair();
    const late = new Extension(
      { name: "forge-late", version: "0.1.0" },
      { transport: pair.extension }
    );
    const started = late.start();
    expect(() => registerForgeProvider(late, forgeHandlers())).toThrow(
      "extension registration is closed after start"
    );
    expect(() =>
      late.tool("late-tool", { inputSchema: { type: "object" } }, async () => ({
        content: [],
        truncated: false,
        bytes: 0,
        duration_ms: 0,
      }))
    ).toThrow("extension registration is closed after start");
    expect(() =>
      late.watchSource("late-watch", {}, async () => ({
        ready: false,
        event_key: "late-watch",
      }))
    ).toThrow("extension registration is closed after start");
    expect(() => late.commandGroup("late", "Late commands")).toThrow(
      "extension registration is closed after start"
    );
    await pair.host.call("initialize", initializeFor(late));
    await expect(started).resolves.toBeDefined();
  });

  it("separates host refusals from public tool failures", async () => {
    const harness = new TestHarness();
    harness.mockHostAPI("sessions/list", () => {
      throw new InvalidParamsError("Host unavailable");
    });
    const extension = new Extension({
      name: "example",
      version: "1.0.0",
      permissions: { requires: ["sessions/list"] },
    });
    const options = { readOnly: true, inputSchema: { type: "object" } };
    extension.tool("list", options, async ({ host }) => {
      await host.sessions.list();
    });
    extension.tool("wrapped", options, async ({ host }) => {
      try {
        await host.sessions.list();
      } catch (cause) {
        throw new Error("Could not load sessions", { cause });
      }
    });
    extension.tool("missing", options, () => {
      throw newToolFailure("tool_not_found", "unknown_record", "Record missing", { id: 42 });
    });
    await harness.loadExtension(extension);
    const call = (handler: string) =>
      harness.call("tools/call", { handler, tool_id: `ext__example__${handler}`, input: {} });
    await expect(call("list")).rejects.toMatchObject({
      code: -32010,
      data: { host_code: -32602, error: "Host unavailable" },
    });
    await expect(call("wrapped")).rejects.toMatchObject({
      code: -32010,
      data: { host_code: -32602, error: "Could not load sessions" },
    });
    await expect(call("missing")).rejects.toMatchObject({
      code: -32010,
      message: "Record missing",
      data: { code: "tool_not_found", domain_code: "unknown_record", details: { id: 42 } },
    });
  });

  it("redacts sensitive tool input from handler errors", async () => {
    const harness = new TestHarness();
    const extension = new Extension({
      name: "secrets",
      version: "0.1.0",
    });

    extension.tool<{ token: string }>(
      "lookup",
      {
        readOnly: true,
        inputSchema: {
          type: "object",
          required: ["token"],
          properties: {
            token: { type: "string" },
          },
        },
        sensitiveInputFields: ["token"],
      },
      async ({ input }) => {
        throw new Error(`backend rejected ${input.token}`);
      }
    );

    await harness.loadExtension(extension);

    await expect(
      harness.call("tools/call", {
        tool_id: "ext__secrets__lookup",
        handler: "lookup",
        input: { token: "secret-token" },
      })
    ).rejects.toMatchObject({
      constructor: ToolExecutionError,
      data: {
        tool_id: "ext__secrets__lookup",
        handler: "lookup",
        error: "backend rejected [REDACTED]",
        input: { token: "[REDACTED]" },
        sensitive_input_fields: ["token"],
      },
    });
  });

  it("matches daemon schema digest fixtures", () => {
    const fixturePath = join(__dirname, "../../test-fixtures/digest/cases.json");
    const fixtures = JSON.parse(readFileSync(fixturePath, "utf8")) as SchemaDigestFixture[];

    expect(fixtures.length).toBeGreaterThan(0);
    for (const fixture of fixtures) {
      expect(canonicalJSON(fixture.schema)).toBe(fixture.canonical);
      expect(schemaDigest(fixture.schema)).toBe(fixture.sha256);
    }
  });
});

function forgeHandlers(): ForgeProviderHandlers {
  return {
    capabilities: () => ({
      served: true,
      available: true,
      provider: "test",
      served_remote: "https://github.com/acme/repo",
    }),
    status: () => ({
      provider: "test",
      pr_number: 7,
      pr_state: "open",
      fetched_at: "2026-08-12T12:00:00Z",
    }),
    createPR: () => ({
      status: "created",
      number: 8,
      url: "https://github.com/acme/repo/pull/8",
    }),
  };
}

function viewFrame(viewSession: string, revision: string, generation: number): ViewFrame {
  return {
    view_session: viewSession,
    revision,
    generation,
    payload: {
      view: "notes.browser",
      sections: [{ rows: [{ id: "note-1", title: "First note" }] }],
    },
    handlers: ["search"],
  };
}

describe("Transcript components", () => {
  const schema = {
    type: "object",
    required: ["id"],
    properties: {
      assignee: { type: "string" },
      title: { type: "string" },
      id: { type: "string" },
      status: { type: "string" },
    },
  };
  const component = {
    id: "issue_card",
    name: "IssueCard",
    title: "Issue",
    props_schema: schema,
    args: ["id", "title", "status", "assignee"],
  };
  const base = {
    name: "linear",
    version: "0.1.0",
    subprocess: { command: "node" },
  };

  it("raises the transcript floor and preserves a higher author floor [UT-048]", () => {
    const resources = { transcript: { components: [component] } };
    expect(new Extension({ ...base, resources }).describe().sdk.min_compozy_version).toBe(
      TRANSCRIPT_COMPONENTS_FLOOR
    );
    expect(
      new Extension({ ...base, resources, min_compozy_version: "2.1.0" }).describe().sdk
        .min_compozy_version
    ).toBe("2.1.0");
    expect(new Extension(base).describe().sdk.min_compozy_version).toBe(SDK_MIN_COMPOZY_VERSION);
  });

  it("keeps explicit argument order and renders through component/render [UT-046]", async () => {
    const pair = createMockTransportPair();
    const extension = new Extension(
      { ...base, resources: { transcript: { components: [component] } } },
      { transport: pair.extension }
    );
    extension.component<{ id: string }>("issue_card", (props, context) =>
      card({ title: props.id }, [text(context.origin)])
    );
    expect(extension.describe().resources.transcript).toEqual({ components: [component] });
    const starting = extension.start();
    await expect(pair.host.call("initialize", initializeFor(extension))).resolves.toMatchObject({
      accepted_capabilities: { provides: ["transcript.component_provider"] },
      implemented_methods: expect.arrayContaining(["component/render"]),
    });
    await starting;
    await expect(
      pair.host.call("component/render", {
        component: "issue_card",
        props: { id: "ENG-142" },
        context: { workspace: "", origin: "preview" },
      })
    ).resolves.toEqual({
      block: { block: "v1", root: card({ title: "ENG-142" }, [text("preview")]) },
    });
  });

  it("rejects integer-index arguments and permits a tool-only schema [UT-045]", () => {
    const numbered = {
      ...component,
      props_schema: { type: "object", required: ["1"], properties: { "1": {}, "2": {} } },
      args: ["2", "1"],
    };
    const extension = new Extension({
      ...base,
      resources: { transcript: { components: [numbered] } },
    });
    expect(() => extension.describe()).toThrow('args: "2" is not a valid argument name');
    expect(
      new Extension({
        ...base,
        resources: { transcript: { components: [{ ...numbered, args: [] }] } },
      }).describe().resources.transcript?.components?.[0]?.args
    ).toEqual([]);
  });
});
