import { InvalidParamsError, NotInitializedError } from "./errors.js";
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
  call<TResult = unknown>(method: string, params?: unknown): Promise<TResult>;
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
  isReady: () => boolean
): Promise<HostMethodResult<TMethod>> {
  if (!isReady()) {
    throw new NotInitializedError();
  }
  return (await transport.call(method, params)) as HostMethodResult<TMethod>;
}

export class HostAPI {
  private readonly isReady: () => boolean;

  public readonly worktrees: {
    get: (params: WorktreesGetParams) => Promise<WorktreesGetResult>;
    remove: (params: WorktreesRemoveParams) => Promise<WorktreesRemoveResult>;
  };

  public readonly sessions: {
    list: (
      params?: Omit<SessionsListParams, "annotation" | "cursor" | "limit">
    ) => Promise<SessionSummary[]>;
    listAnnotated: (
      params: SessionsListParams & Required<Pick<SessionsListParams, "annotation">>
    ) => Promise<SessionsAnnotatedListResult>;
    createChild: (params: SessionsChildCreateParams) => Promise<SessionsChildCreateResult>;
    annotate: (params: SessionsAnnotateParams) => Promise<SessionsAnnotateResult>;
    create: (params: SessionsCreateParams) => Promise<SessionCreateResult>;
    prompt: (params: SessionsPromptParams) => Promise<SessionPromptResult>;
    promptStatus: (params: SessionPromptStatusParams) => Promise<SessionPromptStatusResult>;
    usageSummary: (params: SessionsUsageSummaryParams) => Promise<SessionsUsageSummaryResult>;
    stop: (params: SessionTargetParams) => Promise<Record<string, never>>;
    archive: (params: SessionArchiveParams) => Promise<SessionStatus>;
    unarchive: (params: SessionTargetParams) => Promise<SessionStatus>;
    status: (params: SessionTargetParams) => Promise<SessionStatus>;
    events: (params: SessionEventsParams) => Promise<SessionEvent[]>;
    read: (params: SessionReadParams) => Promise<SessionReadResult>;
    refreshSoul: (params: SessionSoulRefreshParams) => Promise<AgentSoulPayload>;
    health: (params: SessionHealthGetParams) => Promise<SessionHealthResponse>;
    authoredStatus: (params: SessionStatusGetParams) => Promise<SessionStatusResponse>;
  };

  public readonly soul: {
    get: (params: AgentSoulGetParams) => Promise<AgentSoulPayload>;
    validate: (params: AgentSoulValidateParams) => Promise<AgentSoulPayload>;
    put: (params: AgentSoulPutParams) => Promise<AgentSoulMutationResponse>;
    delete: (params: AgentSoulDeleteParams) => Promise<AgentSoulMutationResponse>;
    history: (params: AgentSoulHistoryParams) => Promise<AgentSoulHistoryResponse>;
    rollback: (params: AgentSoulRollbackParams) => Promise<AgentSoulMutationResponse>;
  };

  public readonly heartbeat: {
    get: (params: AgentHeartbeatGetParams) => Promise<HeartbeatPolicyPayload>;
    validate: (params: AgentHeartbeatValidateParams) => Promise<HeartbeatPolicyPayload>;
    put: (params: AgentHeartbeatPutParams) => Promise<HeartbeatMutationResponse>;
    delete: (params: AgentHeartbeatDeleteParams) => Promise<HeartbeatMutationResponse>;
    history: (params: AgentHeartbeatHistoryParams) => Promise<HeartbeatHistoryResponse>;
    rollback: (params: AgentHeartbeatRollbackParams) => Promise<HeartbeatMutationResponse>;
    status: (params: AgentHeartbeatStatusParams) => Promise<HeartbeatStatusResponse>;
    wake: (params: AgentHeartbeatWakeParams) => Promise<HeartbeatWakeResponse>;
  };

  public readonly observe: {
    health: () => Promise<ObserveHealth>;
  };

  public readonly logs: {
    list: (params?: ListLogsParams) => Promise<SessionEvent[]>;
  };

  public readonly skills: {
    list: (params?: SkillsListParams) => Promise<SkillSummary[]>;
  };

  public readonly resources: {
    list: (params?: ResourcesListParams) => Promise<ResourceRecord[]>;
    get: (params: ResourceGetParams) => Promise<ResourceRecord>;
    snapshot: (params: ResourcesSnapshotParams) => Promise<Record<string, never>>;
  };

  public constructor(
    private readonly transport: HostAPITransport,
    options: HostAPIOptions = {}
  ) {
    this.isReady = options.isReady ?? (() => true);

    this.worktrees = {
      get: async params => await this.request("worktrees/get", params),
      remove: async params => await this.request("worktrees/remove", params),
    };
    this.sessions = {
      list: async params => {
        const result = await this.request("sessions/list", params);
        if (!Array.isArray(result)) {
          throw new InvalidParamsError("Expected an unfiltered session list");
        }
        return result;
      },
      listAnnotated: async params => {
        const result = await this.request("sessions/list", params);
        if (Array.isArray(result)) {
          throw new InvalidParamsError("Expected an annotated session page");
        }
        return result;
      },
      createChild: async params => await this.request("sessions/children/create", params),
      annotate: async params => await this.request("sessions/annotate", params),
      create: async params => await this.request("sessions/create", params),
      prompt: async params => await this.request("sessions/prompt", params),
      promptStatus: async params => await this.request("sessions/prompt/status", params),
      stop: async params => await this.request("sessions/stop", params),
      archive: async params => await this.request("sessions/archive", params),
      unarchive: async params => await this.request("sessions/unarchive", params),
      status: async params => await this.request("sessions/status", params),
      events: async params => await this.request("sessions/events", params),
      read: async params => await this.request("sessions/read", params),
      refreshSoul: async params => await this.request("sessions/soul/refresh", params),
      health: async params => await this.request("sessions/health/get", params),
      authoredStatus: async params => await this.request("sessions/status/get", params),
      usageSummary: async params => await this.request("sessions/usage/summary", params),
    };

    this.soul = {
      get: async params => await this.request("agents/soul/get", params),
      validate: async params => await this.request("agents/soul/validate", params),
      put: async params => await this.request("agents/soul/put", params),
      delete: async params => await this.request("agents/soul/delete", params),
      history: async params => await this.request("agents/soul/history", params),
      rollback: async params => await this.request("agents/soul/rollback", params),
    };

    this.heartbeat = {
      get: async params => await this.request("agents/heartbeat/get", params),
      validate: async params => await this.request("agents/heartbeat/validate", params),
      put: async params => await this.request("agents/heartbeat/put", params),
      delete: async params => await this.request("agents/heartbeat/delete", params),
      history: async params => await this.request("agents/heartbeat/history", params),
      rollback: async params => await this.request("agents/heartbeat/rollback", params),
      status: async params => await this.request("agents/heartbeat/status", params),
      wake: async params => await this.request("agents/heartbeat/wake", params),
    };

    this.observe = {
      health: async () => await this.request("observe/health", undefined),
    };

    this.logs = {
      list: async params => await this.request("logs/list", params),
    };

    this.skills = {
      list: async params => await this.request("skills/list", params),
    };

    this.resources = {
      list: async params => {
        validateResourcesListParams(params);
        return await this.request("resources/list", params);
      },
      get: async params => {
        validateResourceGetParams(params);
        return await this.request("resources/get", params);
      },
      snapshot: async params => {
        validateResourcesSnapshotParams(params);
        return await this.request("resources/snapshot", params);
      },
    };
  }

  public async request<TMethod extends HostAPIMethod>(
    method: TMethod,
    params: HostMethodParams<TMethod>
  ): Promise<HostMethodResult<TMethod>> {
    return await callHostMethod(this.transport, method, params, this.isReady);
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
