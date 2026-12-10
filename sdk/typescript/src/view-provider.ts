import type { Extension } from "./extension.js";
import type { ExtensionContext } from "./extension-contract.js";
import { InvalidParamsError } from "./errors.js";
import { assertRegistrationOpen, registerProvideSurface } from "./extension-provide-surface.js";
import { isRequestRecord, requestRecord, requiredString } from "./protocol-params.js";
import type {
  ProfileLens,
  ViewCloseRequest,
  ViewEvent,
  ViewFrame,
  ViewOpenRequest,
} from "./types.js";
import { ViewSessionRegistry } from "./view-session-registry.js";

export const VIEW_PROVIDER_CAPABILITY = "view.provider";
export const VIEW_OPEN_METHOD = "view/open";
export const VIEW_EVENT_METHOD = "view/event";
export const VIEW_CLOSE_METHOD = "view/close";
/** The `view/open` surface of a live transcript component. */
export const TRANSCRIPT_VIEW_SURFACE = "transcript";

export interface ViewProviderHandlers {
  open: (context: ExtensionContext, request: ViewOpenRequest) => Promise<ViewFrame> | ViewFrame;
  event: (
    context: ExtensionContext,
    request: ViewEvent
  ) => Promise<ViewFrame | void> | ViewFrame | void;
  close: (context: ExtensionContext, request: ViewCloseRequest) => Promise<void> | void;
}

export interface ViewProviderOptions {
  registry?: ViewSessionRegistry;
}

interface ViewProviderRoute {
  handlers: ViewProviderHandlers;
  registry: ViewSessionRegistry;
}

interface ViewProviderRoutes {
  palette?: ViewProviderRoute;
  panel?: ViewProviderRoute;
  sessions: Map<string, ViewProviderRoute>;
}

const viewProviders = new WeakMap<Extension, ViewProviderRoutes>();

export function registerViewProvider(
  extension: Extension,
  handlers: ViewProviderHandlers,
  options: ViewProviderOptions = {}
): Extension {
  return registerViewRoute(extension, "palette", handlers, options.registry);
}

export function registerPanelViewProvider(
  extension: Extension,
  handlers: ViewProviderHandlers
): void {
  registerViewRoute(extension, "panel", handlers);
}

function registerViewRoute(
  extension: Extension,
  kind: "palette" | "panel",
  handlers: ViewProviderHandlers,
  registry = new ViewSessionRegistry()
): Extension {
  if (!extension) {
    throw new Error("extension is required");
  }
  if (
    typeof handlers?.open !== "function" ||
    typeof handlers.event !== "function" ||
    typeof handlers.close !== "function"
  ) {
    throw new Error("view provider handlers are required");
  }
  extension[assertRegistrationOpen]();
  let routes = viewProviders.get(extension);
  if (!routes) {
    routes = { sessions: new Map() };
    bindViewMethods(extension, routes);
    viewProviders.set(extension, routes);
  }
  if (routes[kind]) {
    throw new Error(`${VIEW_OPEN_METHOD} is already registered for ${kind}`);
  }
  routes[kind] = { handlers, registry };
  return extension;
}

function bindViewMethods(extension: Extension, routes: ViewProviderRoutes): void {
  extension[registerProvideSurface](VIEW_PROVIDER_CAPABILITY, [
    {
      method: VIEW_OPEN_METHOD,
      handler: async (context, params) => {
        const request = parseOpenRequest(params);
        const route = request.session === undefined ? routes.palette : routes.panel;
        if (!route || routes.sessions.has(request.view_session)) {
          throw new InvalidParamsError("view provider is missing or the session is already open");
        }
        route.registry.open(request);
        routes.sessions.set(request.view_session, route);
        try {
          const frame = await route.handlers.open(context, request);
          validateFrame(frame, request.view_session);
          return frame;
        } catch (error) {
          routes.sessions.delete(request.view_session);
          route.registry.close(request.view_session);
          throw error;
        }
      },
    },
    {
      method: VIEW_EVENT_METHOD,
      handler: async (context, params) => {
        const request = parseEvent(params);
        const route = routes.sessions.get(request.view_session);
        if (!route) {
          throw new InvalidParamsError(`view session is not open: ${request.view_session}`);
        }
        const openRequest = route.registry.require(request.view_session);
        if (openRequest.session === undefined) {
          route.registry.admitGeneration(request.view_session, request.generation);
        }
        const frame = await route.handlers.event(context, request);
        if (frame !== undefined) {
          validateFrame(frame, request.view_session);
        }
        return frame ?? {};
      },
    },
    {
      method: VIEW_CLOSE_METHOD,
      handler: async (context, params) => {
        const request = parseCloseRequest(params);
        const route = routes.sessions.get(request.view_session);
        routes.sessions.delete(request.view_session);
        if (route?.registry.close(request.view_session)) {
          await route.handlers.close(context, request);
        }
        return {};
      },
    },
  ]);
}

function parseOpenRequest(params: unknown): ViewOpenRequest {
  const record = requestRecord(VIEW_OPEN_METHOD, params);
  const args = record.args;
  const capabilities = record.capabilities;
  if (args !== undefined && !isRequestRecord(args)) {
    throw new InvalidParamsError(`${VIEW_OPEN_METHOD} args must be an object`);
  }
  if (
    capabilities !== undefined &&
    (!Array.isArray(capabilities) ||
      capabilities.some(capability => typeof capability !== "string"))
  ) {
    throw new InvalidParamsError(`${VIEW_OPEN_METHOD} capabilities must be an array of strings`);
  }
  const panel = parsePanelContext(record);
  const request: ViewOpenRequest = {
    ...panel,
    view_session: requiredString(VIEW_OPEN_METHOD, record, "view_session"),
    view: requiredString(VIEW_OPEN_METHOD, record, "view"),
    profile_lens: parseProfileLens(VIEW_OPEN_METHOD, record, panel.session !== undefined),
    workspace: "",
    client: "",
    ...(args === undefined ? {} : { args: args as NonNullable<ViewOpenRequest["args"]> }),
    ...(capabilities === undefined ? {} : { capabilities: capabilities as string[] }),
  };
  if (record.surface === TRANSCRIPT_VIEW_SURFACE) {
    return parseTranscriptOpenRequest(record, request);
  }
  request.workspace =
    panel.session?.workspace ?? requiredString(VIEW_OPEN_METHOD, record, "workspace");
  request.client = requiredString(VIEW_OPEN_METHOD, record, "client");
  return request;
}

/**
 * A live transcript component has no palette client, and a User-scope session has no workspace.
 * Both arrive empty. The component, its props, the block, and the agent session are required.
 */
function parseTranscriptOpenRequest(
  record: Record<string, unknown>,
  request: ViewOpenRequest
): ViewOpenRequest {
  if (!isRequestRecord(record.props)) {
    throw new InvalidParamsError(`${VIEW_OPEN_METHOD} props must be an object`);
  }
  return {
    ...request,
    workspace: optionalString(VIEW_OPEN_METHOD, record, "workspace"),
    client: optionalString(VIEW_OPEN_METHOD, record, "client"),
    surface: TRANSCRIPT_VIEW_SURFACE,
    component: requiredString(VIEW_OPEN_METHOD, record, "component"),
    props: record.props as NonNullable<ViewOpenRequest["props"]>,
    block_id: requiredString(VIEW_OPEN_METHOD, record, "block_id"),
    session_id: requiredString(VIEW_OPEN_METHOD, record, "session_id"),
  };
}

function optionalString(method: string, record: Record<string, unknown>, field: string): string {
  const value = record[field];
  if (value === undefined) return "";
  if (typeof value !== "string") {
    throw new InvalidParamsError(`${method} ${field} must be a string`);
  }
  return value;
}

function parsePanelContext(
  record: Record<string, unknown>
): Pick<ViewOpenRequest, "session" | "host"> {
  if (record.session === undefined && record.host === undefined) {
    return {};
  }
  const { session, host } = record;
  if (
    !isRequestRecord(session) ||
    !isRequestRecord(host) ||
    !isRequestRecord(session.annotation) ||
    typeof session.workspace !== "string"
  ) {
    throw new InvalidParamsError("view/open requires panel session and host context");
  }
  const annotation = session.annotation;
  return {
    session: {
      id: requiredString(VIEW_OPEN_METHOD, session, "id"),
      workspace: session.workspace,
      profile_id: requiredString(VIEW_OPEN_METHOD, session, "profile_id"),
      annotation: {
        namespace: requiredString(VIEW_OPEN_METHOD, annotation, "namespace"),
        key: requiredString(VIEW_OPEN_METHOD, annotation, "key"),
        kind: requiredString(VIEW_OPEN_METHOD, annotation, "kind"),
        name: requiredString(VIEW_OPEN_METHOD, annotation, "name"),
        fold: annotation.fold === true,
      },
    },
    host: {
      protocol_version: requiredPositiveInteger(VIEW_OPEN_METHOD, host, "protocol_version"),
      blocks: parseStringList(host.blocks),
      capabilities: parseStringList(host.capabilities),
    },
  };
}

function parseStringList(value: unknown): string[] {
  if (value === null || value === undefined) {
    return [];
  }
  if (!Array.isArray(value) || value.some(item => typeof item !== "string")) {
    throw new InvalidParamsError("view/open host lists must contain strings");
  }
  return value as string[];
}

function parseProfileLens(
  method: string,
  record: Record<string, unknown>,
  allowEmptyName = false
): ProfileLens {
  if (!isRequestRecord(record.profile_lens)) {
    throw new InvalidParamsError(`${method} profile_lens must be an object`);
  }
  return {
    profile_lens_id: requiredString(method, record.profile_lens, "profile_lens_id"),
    profile_name:
      allowEmptyName && record.profile_lens.profile_name === ""
        ? ""
        : requiredString(method, record.profile_lens, "profile_name"),
  };
}

function parseEvent(params: unknown): ViewEvent {
  const record = requestRecord(VIEW_EVENT_METHOD, params);
  const seq = requiredPositiveInteger(VIEW_EVENT_METHOD, record, "seq");
  const generation = requiredPositiveInteger(VIEW_EVENT_METHOD, record, "generation");
  return {
    view_session: requiredString(VIEW_EVENT_METHOD, record, "view_session"),
    handler: requiredString(VIEW_EVENT_METHOD, record, "handler"),
    revision: requiredString(VIEW_EVENT_METHOD, record, "revision"),
    seq,
    generation,
    ...(Array.isArray(record.args) ? { args: record.args as NonNullable<ViewEvent["args"]> } : {}),
    ...(Array.isArray(record.ack_effects) ? { ack_effects: record.ack_effects as string[] } : {}),
    ...(isRequestRecord(record.effect_result)
      ? {
          effect_result: record.effect_result as unknown as NonNullable<ViewEvent["effect_result"]>,
        }
      : {}),
  };
}

function parseCloseRequest(params: unknown): ViewCloseRequest {
  const record = requestRecord(VIEW_CLOSE_METHOD, params);
  const reason = record.reason;
  if (reason !== undefined && typeof reason !== "string") {
    throw new InvalidParamsError(`${VIEW_CLOSE_METHOD} reason must be a string`);
  }
  return {
    view_session: requiredString(VIEW_CLOSE_METHOD, record, "view_session"),
    profile_lens: parseProfileLens(VIEW_CLOSE_METHOD, record, true),
    ...(reason === undefined ? {} : { reason }),
  };
}

function validateFrame(frame: ViewFrame, viewSession: string): void {
  if (!isRequestRecord(frame)) {
    throw new InvalidParamsError("view provider must return a frame object");
  }
  if (frame.view_session !== viewSession) {
    throw new InvalidParamsError("view frame session does not match the request");
  }
  if (typeof frame.revision !== "string" || frame.revision.length === 0) {
    throw new InvalidParamsError("view frame revision is required");
  }
  if (!Number.isSafeInteger(frame.generation) || frame.generation < 0) {
    throw new InvalidParamsError("view frame generation must be a non-negative integer");
  }
  const bodies = [frame.payload, frame.block, frame.patch, frame.collection].filter(
    body => body !== undefined
  );
  if (bodies.length !== 1) {
    throw new InvalidParamsError(
      "view frame must include exactly one of payload, block, patch, or collection"
    );
  }
  if (!Array.isArray(frame.handlers)) {
    throw new InvalidParamsError("view frame handlers are required");
  }
}

function requiredPositiveInteger(
  method: string,
  record: Record<string, unknown>,
  field: string
): number {
  const value = record[field];
  if (!Number.isSafeInteger(value) || (value as number) <= 0) {
    throw new InvalidParamsError(`${method} requires a positive integer ${field}`);
  }
  return value as number;
}
