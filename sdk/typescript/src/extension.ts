import { ExtensionHooks, type HookHandler, type HookOptions } from "./extension-hooks.js";
import { ExtensionSessionPanels, type PanelHandlers } from "./session-panel.js";
import {
  ExtensionHeartbeatSources,
  type HeartbeatSourceHandler,
  type HeartbeatSourceKind,
} from "./heartbeat-source.js";
import {
  ExtensionWatchSources,
  WATCH_POLL_METHOD,
  isWatchSourceMethod,
  type ExtensionWatchSourceHandler,
  type ExtensionWatchSourceOptions,
} from "./watch-source.js";
import { ExtensionComponents, type ComponentHandler } from "./extension-components.js";
import { HostAPI } from "./host-api.js";
import type {
  ExtensionDefinition,
  HealthCheckResult,
  HookEvent,
  ExtensionCommandGroupSpec,
  ExtensionToolRuntimeDescriptor,
  ExtensionToolCallResponse,
  JSONRPCRequestEnvelope,
  JSONValue,
  ShutdownResponse,
} from "./types.js";
import { ExtensionLifecycle } from "./extension-lifecycle.js";
import { StdioTransport, TransportClosedError, type TransportLike } from "./transport.js";
import { dispatchSessionChange, SESSION_CHANGED_METHOD } from "./session-subscriber.js";
import { PROVIDE_TOOLS_METHOD, TOOLS_CALL_METHOD, isToolProviderMethod } from "./capabilities.js";
import {
  InvalidParamsError,
  MethodNotFoundError,
  NotInitializedError,
  ShutdownInProgressError,
} from "./errors.js";

import {
  implementedExtensionMethods,
  parseShutdownRequest,
  transportMethods,
} from "./extension-runtime.js";
import { SDK_VERSION } from "./extension-contract.js";
import { makeExtensionContext, writeExtensionError } from "./extension-context.js";
import { buildExtensionSession } from "./extension-session.js";
import {
  buildExtensionDescribePayload,
  cloneExtensionToolDescriptors,
  defaultExtensionDescribeProcess,
  runExtensionDescribeMode,
} from "./extension-describe.js";
import {
  buildRegisteredTool,
  ensureToolProviderCapability,
} from "./extension-tool-registration.js";
import { callRegisteredTool, provideRegisteredTools } from "./extension-tool-dispatch.js";
import {
  ExtensionProvideSurfaces,
  assertRegistrationOpen,
  registerProvideSurface,
  type ProvideSurfaceRegistration,
} from "./extension-provide-surface.js";
import type {
  ExtensionContext,
  ExtensionHandler,
  ExtensionOptions,
  ExtensionSession,
  ExtensionToolHandler,
  ExtensionToolOptions,
  CloseCallback,
  ReadyCallback,
  RegisteredTool,
} from "./extension-contract.js";

export class Extension {
  private transport: TransportLike;
  private readonly stderr: NodeJS.WritableStream;
  private readonly sdkVersion: string;
  private readonly describeProcess: NonNullable<ExtensionOptions["describeProcess"]>;
  private readonly components = new ExtensionComponents();
  private readonly handlers = new Map<string, ExtensionHandler>();
  private readonly toolHandlers = new Map<string, RegisteredTool>();
  private readonly hooks = new ExtensionHooks();
  private readonly panels = new ExtensionSessionPanels();
  private readonly heartbeatSources = new ExtensionHeartbeatSources();
  private readonly commandGroups: ExtensionCommandGroupSpec[] = [];
  private readonly watchSources = new ExtensionWatchSources({
    bindMethod: method => this.bindMethod(method),
    hasUserHandler: method => this.handlers.has(method),
    makeContext: request => this.makeContext(request),
  });
  private readonly lifecycle: ExtensionLifecycle;
  private readonly requestSignals = new Map<string, AbortSignal>();
  private readonly provideSurfaces = new ExtensionProvideSurfaces({
    handlers: this.handlers,
    validateMethod: method => {
      if (this.toolHandlers.size > 0 && isToolProviderMethod(method)) {
        throw new Error(`${method} is reserved by extension.tool()`);
      }
      if (this.heartbeatSources.hasHandlers() && method === "heartbeat/source_poll")
        throw new Error("heartbeat/source_poll is reserved by extension.heartbeatSource()");
      if (this.watchSources.hasHandlers() && isWatchSourceMethod(method)) {
        throw new Error(`${method} is reserved by extension.watchSource()`);
      }
    },
    bindMethod: method => this.bindMethod(method),
    unbindMethod: method => this.transport.unhandle(method),
  });
  private readonly host: HostAPI;
  private initialized = false;
  private shutdownStarted = false;
  private shutdownDeadlineMS: number | undefined;
  private session: ExtensionSession | undefined;
  private startPromise: Promise<HostAPI> | undefined;
  private resolveStart: ((host: HostAPI) => void) | undefined;
  private rejectStart: ((reason: unknown) => void) | undefined;

  public constructor(
    public readonly definition: ExtensionDefinition,
    options: ExtensionOptions = {}
  ) {
    this.lifecycle = new ExtensionLifecycle(options);
    this.transport = options.transport ?? new StdioTransport();
    this.stderr = options.stderr ?? process.stderr;
    this.sdkVersion = options.sdkVersion ?? SDK_VERSION;
    this.describeProcess = options.describeProcess ?? defaultExtensionDescribeProcess();
    this.host = new HostAPI(
      {
        call: async <TResult>(
          method: string,
          params?: unknown,
          signal?: AbortSignal
        ): Promise<TResult> => {
          if (this.shutdownStarted) throw new ShutdownInProgressError();
          return await this.transport.call<TResult>(method, params, signal);
        },
      },
      { isReady: () => this.initialized }
    );

    this.bindTransportHandlers();
  }

  public bindTransport(transport: TransportLike): this {
    if (this.startPromise) {
      throw new Error("transport may only be swapped before start()");
    }
    this.lifecycle.useCustomTransport();
    this.transport = transport;
    this.bindTransportHandlers();
    return this;
  }

  public handle<TParams = unknown, TResult = unknown>(
    method: string,
    handler: ExtensionHandler<TParams, TResult>
  ): this {
    this[assertRegistrationOpen]();
    const cleanMethod = method.trim();
    if (!cleanMethod) {
      throw new Error("method is required");
    }
    if (cleanMethod === "initialize") {
      throw new Error("initialize is reserved by the SDK");
    }
    const provideOwner = this.provideSurfaces.owner(cleanMethod);
    if (provideOwner) {
      throw new Error(`${cleanMethod} is reserved by ${provideOwner}`);
    }
    if (this.toolHandlers.size > 0 && isToolProviderMethod(cleanMethod)) {
      throw new Error(`${cleanMethod} is reserved by extension.tool()`);
    }
    if (this.heartbeatSources.hasHandlers() && cleanMethod === "heartbeat/source_poll")
      throw new Error("heartbeat/source_poll is reserved by extension.heartbeatSource()");
    if (this.watchSources.hasHandlers() && isWatchSourceMethod(cleanMethod)) {
      throw new Error(`${cleanMethod} is reserved by extension.watchSource()`);
    }
    this.handlers.set(cleanMethod, handler as ExtensionHandler);
    this.bindMethod(cleanMethod);
    return this;
  }

  public [registerProvideSurface](
    capability: string,
    registrations: readonly ProvideSurfaceRegistration[]
  ): this {
    this[assertRegistrationOpen]();
    this.provideSurfaces.register(this.definition, capability, registrations);
    return this;
  }

  /** Registers the program for a panel declared in resources.session_panels. */
  public sessionPanel(id: string, handlers: PanelHandlers): this {
    this[assertRegistrationOpen]();
    this.panels.register(this, id, handlers);
    return this;
  }

  public component<Props>(id: string, handler: ComponentHandler<Props>): this {
    this[assertRegistrationOpen]();
    this.components.register(this, id, handler);
    return this;
  }

  public tool<TInput = unknown>(
    handler: string,
    options: ExtensionToolOptions,
    toolHandler: ExtensionToolHandler<TInput>
  ): this {
    this[assertRegistrationOpen]();
    const cleanHandler = handler.trim();
    if (!cleanHandler) {
      throw new Error("tool handler is required");
    }
    if (this.toolHandlers.has(cleanHandler)) {
      throw new Error(`tool handler already registered: ${cleanHandler}`);
    }
    if (this.handlers.has(PROVIDE_TOOLS_METHOD) || this.handlers.has(TOOLS_CALL_METHOD)) {
      throw new Error("provide_tools and tools/call are reserved by extension.tool()");
    }
    this.toolHandlers.set(
      cleanHandler,
      buildRegisteredTool(this.definition.name, cleanHandler, options, toolHandler)
    );
    ensureToolProviderCapability(this.definition);
    this.bindMethod(PROVIDE_TOOLS_METHOD);
    this.bindMethod(TOOLS_CALL_METHOD);
    return this;
  }

  public hook<Event extends HookEvent>(
    event: Event,
    options: HookOptions,
    handler: HookHandler<Event>
  ): this {
    this[assertRegistrationOpen]();
    this.hooks.register(this.definition, event, options, handler);
    return this;
  }

  public watchSource<TSpec extends JSONValue = JSONValue>(
    kind: string,
    options: ExtensionWatchSourceOptions,
    handler: ExtensionWatchSourceHandler<TSpec>
  ): this {
    this[assertRegistrationOpen]();
    this.watchSources.register(this.definition, kind, options, handler);
    return this;
  }

  public heartbeatSource(
    kind: string,
    options: Omit<HeartbeatSourceKind, "kind">,
    handler: HeartbeatSourceHandler
  ): this {
    this[assertRegistrationOpen]();
    if (!this.heartbeatSources.hasHandlers() && this.handlers.has("heartbeat/source_poll"))
      throw new Error("heartbeat/source_poll is already registered");
    const first = !this.heartbeatSources.hasHandlers();
    this.heartbeatSources.register(this.definition, kind, options, handler);
    if (first) {
      this.handlers.set("heartbeat/source_poll", (_context, params) =>
        this.heartbeatSources.poll(params)
      );
      this.bindMethod("heartbeat/source_poll");
    }
    return this;
  }
  public commandGroup(path: string, summary: string): this {
    this[assertRegistrationOpen]();
    this.commandGroups.push({ path: path.trim(), summary: summary.trim() });
    return this;
  }
  public [assertRegistrationOpen](): void {
    if (this.initialized || this.startPromise || this.shutdownStarted) {
      throw new Error("extension registration is closed after start");
    }
  }
  public onReady(callback: ReadyCallback): this {
    this.lifecycle.onReady(callback);
    return this;
  }
  public onClose(callback: CloseCallback): this {
    this.lifecycle.onClose(callback);
    return this;
  }
  public async start(): Promise<HostAPI> {
    if (this.startPromise) return await this.startPromise;
    this.lifecycle.reserveStdout();
    if (this.describeProcess.argv.at(-2) === "--hook") {
      await this.hooks.run(this.describeProcess);
      return this.host;
    }
    if (runExtensionDescribeMode(this.describeProcess, () => this.describe())) {
      return this.host;
    }
    this.startPromise = new Promise<HostAPI>((resolve, reject) => {
      this.resolveStart = resolve;
      this.rejectStart = reject;
    });
    this.transport.onTransportError(error => {
      if (!this.initialized) this.rejectStart?.(error);
      if (this.transport instanceof StdioTransport) {
        this.shutdownStarted = true;
        void this.lifecycle
          .close(this.session?.runtime.shutdown_timeout_ms ?? 1000)
          .finally(() => this.lifecycle.exitIfBusy());
      }
      if (!(this.initialized && error instanceof TransportClosedError)) {
        writeExtensionError(this.stderr, "transport error", error);
      }
    });
    this.transport.start();
    return await this.startPromise;
  }
  public getImplementedMethods(): string[] {
    return implementedExtensionMethods(
      this.handlers.keys(),
      this.toolHandlers.size > 0,
      this.watchSources.implementedMethods()
    );
  }

  public getSupportedHookEvents(): HookEvent[] {
    return (this.definition.supported_hook_events ?? []).map(item => item.event);
  }

  public getToolDescriptors(): ExtensionToolRuntimeDescriptor[] {
    return cloneExtensionToolDescriptors(this.toolHandlers.values());
  }

  public describe() {
    return buildExtensionDescribePayload({
      definition: this.definition,
      tools: this.getToolDescriptors(),
      commandGroups: this.commandGroups.map(group => ({ ...group })),
      watchSourceKinds: this.watchSources.kinds(),
      heartbeatSourceKinds: this.heartbeatSources.kinds(),
      sdkVersion: this.sdkVersion,
    });
  }

  private bindTransportHandlers(): void {
    for (const method of transportMethods(this.handlers.keys(), this.toolHandlers.size > 0)) {
      this.bindMethod(method);
    }
    this.watchSources.bindMethods();
  }

  private bindMethod(method: string): void {
    this.transport.handle(method, (params, request, signal) =>
      this.lifecycle.request(method, signal, active =>
        this.dispatch(method, params, request, active)
      )
    );
  }

  private async dispatch(
    method: string,
    params: unknown,
    request: JSONRPCRequestEnvelope,
    signal: AbortSignal
  ): Promise<unknown> {
    if (request.id === undefined && method === SESSION_CHANGED_METHOD) {
      return dispatchSessionChange(this.handlers.get(method), params, {
        request,
        signal,
        host: this.host,
        stderr: this.stderr,
        session: this.shutdownStarted ? undefined : this.session,
      });
    }
    const requestKey = this.requestKey(request);
    this.requestSignals.set(requestKey, signal);
    try {
      if (method === "initialize") {
        return await this.handleInitialize(params);
      }
      if (!this.initialized || !this.session) {
        throw new NotInitializedError();
      }
      if (this.shutdownStarted && method !== "shutdown") {
        throw new ShutdownInProgressError(
          this.shutdownDeadlineMS === undefined ? {} : { deadline_ms: this.shutdownDeadlineMS }
        );
      }

      switch (method) {
        case "health_check":
          return await this.handleHealthCheck(request, params);
        case "shutdown":
          return await this.handleShutdown(request, params);
        case PROVIDE_TOOLS_METHOD:
          return provideRegisteredTools(this.getToolDescriptors());
        case TOOLS_CALL_METHOD:
          return await this.handleToolCall(request, params);
        case WATCH_POLL_METHOD:
          return await this.watchSources.handlePoll(request, params);
        default:
          return await this.handleUserMethod(method, request, params);
      }
    } finally {
      this.requestSignals.delete(requestKey);
    }
  }

  private async handleInitialize(params: unknown) {
    if (this.initialized) throw new InvalidParamsError("initialize may only be called once");

    const { response, session } = buildExtensionSession({
      definition: this.definition,
      params,
      implementedMethods: this.getImplementedMethods(),
      supportedHookEvents: this.getSupportedHookEvents(),
      watchSourceKinds: this.watchSources.kinds(),
      heartbeatSourceKinds: this.heartbeatSources.kinds(),
      sdkVersion: this.sdkVersion,
    });
    this.initialized = true;
    this.session = session;

    setImmediate(() => {
      void this.finishInitialization();
    });

    return response;
  }

  private async finishInitialization(): Promise<void> {
    if (!this.session) return;
    await this.lifecycle.ready(this.host, this.session);
    this.resolveStart?.(this.host);
    this.resolveStart = undefined;
    this.rejectStart = undefined;
  }

  private async handleHealthCheck(
    request: JSONRPCRequestEnvelope,
    params: unknown
  ): Promise<HealthCheckResult> {
    const customHandler = this.handlers.get("health_check");
    if (!customHandler) {
      return { healthy: true, message: "", details: {} };
    }
    return (await customHandler(this.makeContext(request), params as never)) as HealthCheckResult;
  }

  private async handleShutdown(
    request: JSONRPCRequestEnvelope,
    params: unknown
  ): Promise<ShutdownResponse> {
    const shutdownRequest = parseShutdownRequest(params);
    this.shutdownStarted = true;
    this.shutdownDeadlineMS = shutdownRequest.deadline_ms;

    const drain = this.lifecycle.close(shutdownRequest.deadline_ms);
    try {
      const handler = this.handlers.get("shutdown");
      const result = await handler?.(this.makeContext(request), shutdownRequest);
      return (result as ShutdownResponse | undefined) ?? { acknowledged: true };
    } finally {
      await drain;
      this.lifecycle.exitIfBusy();
    }
  }

  private async handleToolCall(
    request: JSONRPCRequestEnvelope,
    params: unknown
  ): Promise<ExtensionToolCallResponse> {
    return await callRegisteredTool(this.toolHandlers, params, this.makeContext(request));
  }

  private async handleUserMethod(
    method: string,
    request: JSONRPCRequestEnvelope,
    params: unknown
  ): Promise<unknown> {
    const handler = this.handlers.get(method);
    if (!handler) {
      throw new MethodNotFoundError(method);
    }
    return await handler(this.makeContext(request), params as never);
  }

  private makeContext(request: JSONRPCRequestEnvelope): ExtensionContext {
    const requestKey = this.requestKey(request);
    const signal = this.requestSignals.get(requestKey) ?? new AbortController().signal;
    return makeExtensionContext(request, signal, this.host, this.session, this.stderr);
  }

  private requestKey(request: JSONRPCRequestEnvelope): string {
    return `${typeof request.id}:${String(request.id)}`;
  }
}
