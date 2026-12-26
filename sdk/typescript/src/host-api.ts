import { InvalidParamsError, NotInitializedError, markHostError } from "./errors.js";
import type {
  AgentHeartbeatDeleteParams,
  AgentHeartbeatGetParams,
  AgentHeartbeatHistoryParams,
  AgentHeartbeatPutParams,
  AgentHeartbeatRollbackParams,
  AgentHeartbeatStatusParams,
  AgentHeartbeatValidateParams,
  AgentHeartbeatWakeParams,
  AgentSoulDeleteParams,
  AgentSoulGetParams,
  AgentSoulHistoryResponse,
  AgentSoulHistoryParams,
  AgentSoulMutationResponse,
  AgentSoulPayload,
  AgentSoulPutParams,
  AgentSoulRollbackParams,
  AgentSoulValidateParams,
  HeartbeatHistoryResponse,
  HeartbeatMutationResponse,
  HeartbeatPolicyPayload,
  HeartbeatStatusResponse,
  HeartbeatWakeResponse,
  HostAPIMethod,
  HostAPIMethodMap,
  ListLogsParams,
  ObserveHealth,
  ResourceGetParams,
  ResourceRecord,
  ResourcesListParams,
  ResourcesSnapshotParams,
  SessionArchiveParams,
  SessionCreateResult,
  SessionEvent,
  SessionHealthGetParams,
  SessionHealthResponse,
  SessionPromptResult,
  SessionPromptStatusParams,
  SessionPromptStatusResult,
  SessionReadParams,
  SessionReadResult,
  SessionSoulRefreshParams,
  SessionStatus,
  SessionStatusGetParams,
  SessionStatusResponse,
  SessionSummary,
  WorktreesGetParams,
  WorktreesGetResult,
  WorktreesRemoveParams,
  WorktreesRemoveResult,
  SkillSummary,
  SkillsListParams,
  SessionsAnnotatedListResult,
  SessionsAnnotateParams,
  SessionsAnnotateResult,
  SessionsChildCreateParams,
  SessionsChildCreateResult,
  SessionsCreateParams,
  SessionsListParams,
  SessionsPromptParams,
  SessionsUsageSummaryParams,
  SessionsUsageSummaryResult,
  SessionTargetParams,
  SessionEventsParams,
} from "./types.js";

interface HostAPITransport {
  call<TResult = unknown>(method: string, params?: unknown, signal?: AbortSignal): Promise<TResult>;
}

export interface HostCallOptions {
  signal?: AbortSignal;
}

interface HostAPIOptions {
  isReady?: () => boolean;
}

type HostMethodParams<TMethod extends HostAPIMethod> = HostAPIMethodMap[TMethod]["params"];
type HostMethodResult<TMethod extends HostAPIMethod> = HostAPIMethodMap[TMethod]["result"];

async function callHostMethod<TMethod extends HostAPIMethod>(
  transport: HostAPITransport,
  method: TMethod,
  params: HostMethodParams<TMethod>,
  isReady: () => boolean,
  options?: HostCallOptions
): Promise<HostMethodResult<TMethod>> {
  if (!isReady()) {
    throw new NotInitializedError();
  }
  options?.signal?.throwIfAborted();
  try {
    return await transport.call<HostMethodResult<TMethod>>(method, params, options?.signal);
  } catch (error) {
    markHostError(error);
    throw error;
  }
}

export class HostAPI {
  private readonly isReady: () => boolean;

  public readonly worktrees: {
    get: (params: WorktreesGetParams, options?: HostCallOptions) => Promise<WorktreesGetResult>;
    remove: (
      params: WorktreesRemoveParams,
      options?: HostCallOptions
    ) => Promise<WorktreesRemoveResult>;
  };

  public readonly sessions: {
    list: (
      params?: Omit<SessionsListParams, "annotation" | "cursor" | "limit">,
      options?: HostCallOptions
    ) => Promise<SessionSummary[]>;
    listAnnotated: (
      params: SessionsListParams & Required<Pick<SessionsListParams, "annotation">>,
      options?: HostCallOptions
    ) => Promise<SessionsAnnotatedListResult>;
    createChild: (
      params: SessionsChildCreateParams,
      options?: HostCallOptions
    ) => Promise<SessionsChildCreateResult>;
    annotate: (
      params: SessionsAnnotateParams,
      options?: HostCallOptions
    ) => Promise<SessionsAnnotateResult>;
    create: (
      params: SessionsCreateParams,
      options?: HostCallOptions
    ) => Promise<SessionCreateResult>;
    prompt: (
      params: SessionsPromptParams,
      options?: HostCallOptions
    ) => Promise<SessionPromptResult>;
    promptStatus: (
      params: SessionPromptStatusParams,
      options?: HostCallOptions
    ) => Promise<SessionPromptStatusResult>;
    usageSummary: (
      params: SessionsUsageSummaryParams,
      options?: HostCallOptions
    ) => Promise<SessionsUsageSummaryResult>;
    stop: (
      params: SessionTargetParams,
      options?: HostCallOptions
    ) => Promise<Record<string, never>>;
    archive: (params: SessionArchiveParams, options?: HostCallOptions) => Promise<SessionStatus>;
    unarchive: (params: SessionTargetParams, options?: HostCallOptions) => Promise<SessionStatus>;
    status: (params: SessionTargetParams, options?: HostCallOptions) => Promise<SessionStatus>;
    events: (params: SessionEventsParams, options?: HostCallOptions) => Promise<SessionEvent[]>;
    read: (params: SessionReadParams, options?: HostCallOptions) => Promise<SessionReadResult>;
    refreshSoul: (
      params: SessionSoulRefreshParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulPayload>;
    health: (
      params: SessionHealthGetParams,
      options?: HostCallOptions
    ) => Promise<SessionHealthResponse>;
    authoredStatus: (
      params: SessionStatusGetParams,
      options?: HostCallOptions
    ) => Promise<SessionStatusResponse>;
  };

  public readonly soul: {
    get: (params: AgentSoulGetParams, options?: HostCallOptions) => Promise<AgentSoulPayload>;
    validate: (
      params: AgentSoulValidateParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulPayload>;
    put: (
      params: AgentSoulPutParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulMutationResponse>;
    delete: (
      params: AgentSoulDeleteParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulMutationResponse>;
    history: (
      params: AgentSoulHistoryParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulHistoryResponse>;
    rollback: (
      params: AgentSoulRollbackParams,
      options?: HostCallOptions
    ) => Promise<AgentSoulMutationResponse>;
  };

  public readonly heartbeat: {
    get: (
      params: AgentHeartbeatGetParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatPolicyPayload>;
    validate: (
      params: AgentHeartbeatValidateParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatPolicyPayload>;
    put: (
      params: AgentHeartbeatPutParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatMutationResponse>;
    delete: (
      params: AgentHeartbeatDeleteParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatMutationResponse>;
    history: (
      params: AgentHeartbeatHistoryParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatHistoryResponse>;
    rollback: (
      params: AgentHeartbeatRollbackParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatMutationResponse>;
    status: (
      params: AgentHeartbeatStatusParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatStatusResponse>;
    wake: (
      params: AgentHeartbeatWakeParams,
      options?: HostCallOptions
    ) => Promise<HeartbeatWakeResponse>;
  };

  public readonly observe: {
    health: (options?: HostCallOptions) => Promise<ObserveHealth>;
  };

  public readonly logs: {
    list: (params?: ListLogsParams, options?: HostCallOptions) => Promise<SessionEvent[]>;
  };

  public readonly skills: {
    list: (params?: SkillsListParams, options?: HostCallOptions) => Promise<SkillSummary[]>;
  };

  public readonly resources: {
    list: (params?: ResourcesListParams, options?: HostCallOptions) => Promise<ResourceRecord[]>;
    get: (params: ResourceGetParams, options?: HostCallOptions) => Promise<ResourceRecord>;
    snapshot: (
      params: ResourcesSnapshotParams,
      options?: HostCallOptions
    ) => Promise<Record<string, never>>;
  };

  public constructor(
    private readonly transport: HostAPITransport,
    options: HostAPIOptions = {}
  ) {
    this.isReady = options.isReady ?? (() => true);

    this.worktrees = {
      get: async (params, callOptions) => await this.request("worktrees/get", params, callOptions),
      remove: async (params, callOptions) =>
        await this.request("worktrees/remove", params, callOptions),
    };
    this.sessions = {
      list: async (params, callOptions) => {
        const result = await this.request("sessions/list", params, callOptions);
        if (!Array.isArray(result)) {
          throw new InvalidParamsError("Expected an unfiltered session list");
        }
        return result;
      },
      listAnnotated: async (params, callOptions) => {
        const result = await this.request("sessions/list", params, callOptions);
        if (Array.isArray(result)) {
          throw new InvalidParamsError("Expected an annotated session page");
        }
        return result;
      },
      createChild: async (params, callOptions) =>
        await this.request("sessions/children/create", params, callOptions),
      annotate: async (params, callOptions) =>
        await this.request("sessions/annotate", params, callOptions),
      create: async (params, callOptions) =>
        await this.request("sessions/create", params, callOptions),
      prompt: async (params, callOptions) =>
        await this.request("sessions/prompt", params, callOptions),
      promptStatus: async (params, callOptions) =>
        await this.request("sessions/prompt/status", params, callOptions),
      stop: async (params, callOptions) => await this.request("sessions/stop", params, callOptions),
      archive: async (params, callOptions) =>
        await this.request("sessions/archive", params, callOptions),
      unarchive: async (params, callOptions) =>
        await this.request("sessions/unarchive", params, callOptions),
      status: async (params, callOptions) =>
        await this.request("sessions/status", params, callOptions),
      events: async (params, callOptions) =>
        await this.request("sessions/events", params, callOptions),
      read: async (params, callOptions) => await this.request("sessions/read", params, callOptions),
      refreshSoul: async (params, callOptions) =>
        await this.request("sessions/soul/refresh", params, callOptions),
      health: async (params, callOptions) =>
        await this.request("sessions/health/get", params, callOptions),
      authoredStatus: async (params, callOptions) =>
        await this.request("sessions/status/get", params, callOptions),
      usageSummary: async (params, callOptions) =>
        await this.request("sessions/usage/summary", params, callOptions),
    };

    this.soul = {
      get: async (params, callOptions) =>
        await this.request("agents/soul/get", params, callOptions),
      validate: async (params, callOptions) =>
        await this.request("agents/soul/validate", params, callOptions),
      put: async (params, callOptions) =>
        await this.request("agents/soul/put", params, callOptions),
      delete: async (params, callOptions) =>
        await this.request("agents/soul/delete", params, callOptions),
      history: async (params, callOptions) =>
        await this.request("agents/soul/history", params, callOptions),
      rollback: async (params, callOptions) =>
        await this.request("agents/soul/rollback", params, callOptions),
    };

    this.heartbeat = {
      get: async (params, callOptions) =>
        await this.request("agents/heartbeat/get", params, callOptions),
      validate: async (params, callOptions) =>
        await this.request("agents/heartbeat/validate", params, callOptions),
      put: async (params, callOptions) =>
        await this.request("agents/heartbeat/put", params, callOptions),
      delete: async (params, callOptions) =>
        await this.request("agents/heartbeat/delete", params, callOptions),
      history: async (params, callOptions) =>
        await this.request("agents/heartbeat/history", params, callOptions),
      rollback: async (params, callOptions) =>
        await this.request("agents/heartbeat/rollback", params, callOptions),
      status: async (params, callOptions) =>
        await this.request("agents/heartbeat/status", params, callOptions),
      wake: async (params, callOptions) =>
        await this.request("agents/heartbeat/wake", params, callOptions),
    };

    this.observe = {
      health: async callOptions => await this.request("observe/health", undefined, callOptions),
    };

    this.logs = {
      list: async (params, callOptions) => await this.request("logs/list", params, callOptions),
    };

    this.skills = {
      list: async (params, callOptions) => await this.request("skills/list", params, callOptions),
    };

    this.resources = {
      list: async (params, callOptions) => {
        validateResourcesListParams(params);
        return await this.request("resources/list", params, callOptions);
      },
      get: async (params, callOptions) => {
        validateResourceGetParams(params);
        return await this.request("resources/get", params, callOptions);
      },
      snapshot: async (params, callOptions) => {
        validateResourcesSnapshotParams(params);
        return await this.request("resources/snapshot", params, callOptions);
      },
    };
  }

  public async request<TMethod extends HostAPIMethod>(
    method: TMethod,
    params: HostMethodParams<TMethod>,
    options?: HostCallOptions
  ): Promise<HostMethodResult<TMethod>> {
    return await callHostMethod(this.transport, method, params, this.isReady, options);
  }
}

function validateResourcesListParams(params: ResourcesListParams | undefined): void {
  if (params === undefined) {
    return;
  }
  if (!isRecord(params)) {
    throw new InvalidParamsError("resources.list params must be an object");
  }
  if (params.kind !== undefined) {
    assertNonEmptyString(params.kind, "resources.list kind");
  }
  if (params.scope !== undefined) {
    validateResourceScope(params.scope, "resources.list scope");
  }
  const limit = params.limit;
  if (
    limit !== undefined &&
    limit !== null &&
    (typeof limit !== "number" || !Number.isInteger(limit) || limit < 0)
  ) {
    throw new InvalidParamsError("resources.list limit must be a non-negative integer");
  }
}

function validateResourceGetParams(params: ResourceGetParams): void {
  if (!isRecord(params)) {
    throw new InvalidParamsError("resources.get params must be an object");
  }
  assertNonEmptyString(params.kind, "resources.get kind");
  assertNonEmptyString(params.id, "resources.get id");
}

function validateResourcesSnapshotParams(params: ResourcesSnapshotParams): void {
  if (!isRecord(params)) {
    throw new InvalidParamsError("resources.snapshot params must be an object");
  }
  if (!Number.isInteger(params.source_version) || params.source_version <= 0) {
    throw new InvalidParamsError("resources.snapshot source_version must be a positive integer");
  }
  if (!Array.isArray(params.records)) {
    throw new InvalidParamsError("resources.snapshot records must be an array");
  }

  for (const [index, record] of params.records.entries()) {
    if (!isRecord(record)) {
      throw new InvalidParamsError(`resources.snapshot records[${index}] must be an object`);
    }
    assertNonEmptyString(record.kind, `resources.snapshot records[${index}].kind`);
    assertNonEmptyString(record.id, `resources.snapshot records[${index}].id`);
    validateResourceScope(record.scope, `resources.snapshot records[${index}].scope`);
    if (!Object.prototype.hasOwnProperty.call(record, "spec") || record.spec === undefined) {
      throw new InvalidParamsError(`resources.snapshot records[${index}].spec is required`);
    }
  }
}

function validateResourceScope(scope: unknown, field: string): void {
  if (!isRecord(scope)) {
    throw new InvalidParamsError(`${field} must be an object`);
  }
  if (scope.kind !== "global" && scope.kind !== "workspace") {
    throw new InvalidParamsError(`${field}.kind must be "global" or "workspace"`);
  }

  const id = typeof scope.id === "string" ? scope.id.trim() : "";
  if (scope.kind === "global" && id !== "") {
    throw new InvalidParamsError(`${field}.id must be empty for global scope`);
  }
  if (scope.kind === "workspace" && id === "") {
    throw new InvalidParamsError(`${field}.id is required for workspace scope`);
  }
}

function assertNonEmptyString(value: unknown, field: string): void {
  if (typeof value !== "string" || value.trim() === "") {
    throw new InvalidParamsError(`${field} is required`);
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}
