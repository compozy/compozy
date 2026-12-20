import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import { createStreamEventSource } from "@/lib/ticketed-event-source";

import type {
  AddComputerRequest,
  AvailableComputersResponse,
  ComputerChangePayload,
  ComputerListResponse,
  ComputerPayload,
  ComputerPlacementRequest,
  ComputerPlacementResponse,
  ComputerSetupAnswerRequest,
  ComputerSetupCanceledPayload,
  ComputerSetupStartedPayload,
  ComputerSetupStatusPayload,
  ComputerSSHHostsResponse,
  ComputerUpdateStartedPayload,
  HostResourcesResponse,
  LocalComputerPayload,
  PatchComputerRequest,
  PatchLocalComputerRequest,
  RemoveComputerResponse,
} from "../types";

function extractErrorDetails(error: unknown): Record<string, string> | undefined {
  if (error == null || typeof error !== "object") return undefined;
  const candidate = Reflect.get(error, "details");
  if (candidate == null || typeof candidate !== "object") return undefined;
  const result: Record<string, string> = {};
  for (const [key, value] of Object.entries(candidate as Record<string, unknown>)) {
    if (typeof value === "string") {
      result[key] = value;
    }
  }
  return Object.keys(result).length > 0 ? result : undefined;
}

export class ComputersApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code?: string,
    public readonly details?: Record<string, string>
  ) {
    super(message);
    this.name = "ComputersApiError";
  }
}

function throwComputersError(fallback: string, response: Response, error: unknown): never {
  throw new ComputersApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    apiErrorCode(error),
    extractErrorDetails(error)
  );
}

export async function fetchComputers(signal?: AbortSignal): Promise<ComputerListResponse> {
  const { data, error, response } = await apiClient.GET("/api/computers", { signal });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_fetch_computers({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_fetch_computers({}, { locale: getLocale() })
  );
}

export async function fetchComputer(id: string, signal?: AbortSignal): Promise<ComputerPayload> {
  const { data, error, response } = await apiClient.GET("/api/computers/{id}", {
    params: { path: { id } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_fetch_computer_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_fetch_computer_id({ id }, { locale: getLocale() })
  );
}

export async function patchComputer(
  id: string,
  body: PatchComputerRequest,
  signal?: AbortSignal
): Promise<ComputerPayload> {
  const { data, error, response } = await apiClient.PATCH("/api/computers/{id}", {
    params: { path: { id } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_update_computer_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_update_computer_id({ id }, { locale: getLocale() })
  );
}

export async function patchLocalComputer(
  body: PatchLocalComputerRequest,
  signal?: AbortSignal
): Promise<LocalComputerPayload> {
  const { data, error, response } = await apiClient.PATCH("/api/computers/local", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_update_local_computer_settings({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_update_local_computer_settings({}, { locale: getLocale() })
  );
}

export async function previewComputerPlacement(
  body: ComputerPlacementRequest,
  signal?: AbortSignal
): Promise<ComputerPlacementResponse> {
  const { data, error, response } = await apiClient.POST("/api/computers/placement", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_preview_auto_placement({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_preview_auto_placement({}, { locale: getLocale() })
  );
}

export async function fetchHostResources(
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<HostResourcesResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/host/resources", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_read_host_resources({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_read_host_resources({}, { locale: getLocale() })
  );
}

export async function fetchAvailableComputers(
  signal?: AbortSignal
): Promise<AvailableComputersResponse> {
  const { data, error, response } = await apiClient.GET("/api/computers/available", { signal });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_fetch_available_computers({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_fetch_available_computers({}, { locale: getLocale() })
  );
}

export async function addAccountComputer(
  computerId: string,
  name?: string,
  signal?: AbortSignal
): Promise<ComputerPayload> {
  const body: AddComputerRequest = {
    kind: "account",
    computer_id: computerId,
    ...(name ? { name } : {}),
  };
  const { data, error, response } = await apiClient.POST("/api/computers", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_add_computer({}, { locale: getLocale() }),
      response,
      error
    );
  }
  const resolved = requireResponseData(
    data,
    response,
    m.computers_failed_to_add_computer({}, { locale: getLocale() })
  );
  if (!("id" in resolved)) {
    throw new ComputersApiError(
      m.computers_unexpected_setup_response_when_adding_account_computer(
        {},
        { locale: getLocale() }
      ),
      500
    );
  }
  return resolved;
}

export async function startSSHComputerSetup(
  input: {
    host: string;
    user?: string;
    port?: number;
    name?: string;
    trust_host_fingerprint?: string;
  },
  signal?: AbortSignal
): Promise<ComputerSetupStartedPayload> {
  const body: AddComputerRequest = {
    kind: "ssh",
    host: input.host,
    ...(input.user ? { user: input.user } : {}),
    ...(input.port ? { port: input.port } : {}),
    ...(input.name ? { name: input.name } : {}),
    ...(input.trust_host_fingerprint
      ? { trust_host_fingerprint: input.trust_host_fingerprint }
      : {}),
  };
  const { data, error, response } = await apiClient.POST("/api/computers", { body, signal });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_start_ssh_setup({}, { locale: getLocale() }),
      response,
      error
    );
  }
  const resolved = requireResponseData(
    data,
    response,
    m.computers_failed_to_start_ssh_setup({}, { locale: getLocale() })
  );
  if (!("setup_id" in resolved)) {
    throw new ComputersApiError(
      m.computers_unexpected_computer_response_when_starting_ssh_setup({}, { locale: getLocale() }),
      500
    );
  }
  return resolved;
}

export async function removeComputer(
  id: string,
  options: { unlink?: boolean; uninstall?: boolean } = {},
  signal?: AbortSignal
): Promise<RemoveComputerResponse> {
  const { data, error, response } = await apiClient.DELETE("/api/computers/{id}", {
    params: {
      path: { id },
      query: {
        ...(options.unlink !== undefined ? { unlink: options.unlink } : {}),
        ...(options.uninstall !== undefined ? { uninstall: options.uninstall } : {}),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_remove_computer_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_remove_computer_id({ id }, { locale: getLocale() })
  );
}

export async function removeComputerRoute(
  id: string,
  routeId: string,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/computers/{id}/routes/{route_id}", {
    params: { path: { id, route_id: routeId } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_remove_route_route_id({ route_id: routeId }, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function fetchComputerSSHHosts(
  signal?: AbortSignal
): Promise<ComputerSSHHostsResponse> {
  const { data, error, response } = await apiClient.GET("/api/computers/ssh-hosts", { signal });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_discover_ssh_hosts({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_discover_ssh_hosts({}, { locale: getLocale() })
  );
}

export async function fetchComputerSetupStatus(
  setupId: string,
  waitMs?: number,
  signal?: AbortSignal
): Promise<ComputerSetupStatusPayload> {
  const { data, error, response } = await apiClient.GET("/api/computers/setups/{setup_id}", {
    params: {
      path: { setup_id: setupId },
      ...(waitMs !== undefined ? { query: { wait_ms: waitMs } } : {}),
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_read_ssh_setup_status({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_read_ssh_setup_status({}, { locale: getLocale() })
  );
}

export async function answerComputerSetup(
  setupId: string,
  body: ComputerSetupAnswerRequest,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.POST("/api/computers/setups/{setup_id}/answer", {
    params: { path: { setup_id: setupId } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_answer_ssh_setup_prompt({}, { locale: getLocale() }),
      response,
      error
    );
  }
}

export async function cancelComputerSetup(
  setupId: string,
  signal?: AbortSignal
): Promise<ComputerSetupCanceledPayload> {
  const { data, error, response } = await apiClient.DELETE("/api/computers/setups/{setup_id}", {
    params: { path: { setup_id: setupId } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_cancel_ssh_setup({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_cancel_ssh_setup({}, { locale: getLocale() })
  );
}

export async function startComputerUpdate(
  id: string,
  signal?: AbortSignal
): Promise<ComputerUpdateStartedPayload> {
  const { data, error, response } = await apiClient.POST("/api/computers/{id}/update", {
    params: { path: { id } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwComputersError(
      m.computers_failed_to_update_computer_id({ id }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.computers_failed_to_update_computer_id({ id }, { locale: getLocale() })
  );
}

export interface ComputersStreamHandlers {
  onComputerChanged?: (change: ComputerChangePayload) => void;
  onComputerSetup?: (change: ComputerChangePayload) => void;
  onReset?: () => void;
  onError?: () => void;
}

function unwrapComputerEventData(raw: string): ComputerChangePayload {
  try {
    const parsed = JSON.parse(raw) as ComputerChangePayload | { data?: ComputerChangePayload };
    if (parsed && typeof parsed === "object" && "data" in parsed && parsed.data) {
      return parsed.data;
    }
    return parsed as ComputerChangePayload;
  } catch {
    return {};
  }
}

export function openComputersStream(
  handlers: ComputersStreamHandlers,
  options: { url?: string } = {}
): () => void {
  if (typeof EventSource === "undefined") {
    return () => undefined;
  }
  const source = new EventSource(options.url ?? "/api/computers/stream");
  const onChanged = (event: MessageEvent<string>) => {
    handlers.onComputerChanged?.(unwrapComputerEventData(event.data));
  };
  const onSetup = (event: MessageEvent<string>) => {
    handlers.onComputerSetup?.(unwrapComputerEventData(event.data));
  };
  const onReset = () => {
    handlers.onReset?.();
  };
  const onError = () => {
    handlers.onError?.();
  };
  source.addEventListener("computer.changed", onChanged);
  source.addEventListener("computer.setup", onSetup);
  source.addEventListener("stream_reset", onReset);
  source.addEventListener("error", onError);
  return () => {
    source.removeEventListener("computer.changed", onChanged);
    source.removeEventListener("computer.setup", onSetup);
    source.removeEventListener("stream_reset", onReset);
    source.removeEventListener("error", onError);
    source.close();
  };
}

/** Only registry reads may resume after a terminal closure. Setup prompts must stay on their own stream. */
export function openComputerRegistryStream(
  handlers: Pick<ComputersStreamHandlers, "onComputerChanged" | "onReset">
): () => void {
  if (typeof EventSource === "undefined") return () => undefined;
  const source = createStreamEventSource("/api/computers/stream", {
    resumeWithLastEventId: true,
    retryClosedEventSource: true,
  });
  let hasCursor = false;
  let interrupted = false;
  source.onopen = () => {
    // Without Last-Event-ID the server sends neither replay nor a reset after a gap.
    if (interrupted && !hasCursor) handlers.onReset?.();
    interrupted = false;
  };
  source.onerror = () => {
    interrupted = true;
  };
  const onFrame = (event: Event) => {
    if (!(event instanceof MessageEvent)) return;
    hasCursor = Boolean(event.lastEventId);
    if (event.type === "stream_reset") handlers.onReset?.();
    if (event.type === "computer.changed" && typeof event.data === "string") {
      handlers.onComputerChanged?.(unwrapComputerEventData(event.data));
    }
  };
  source.addEventListener("computer.changed", onFrame);
  // Setup frames advance the shared cursor without initiating any setup action.
  source.addEventListener("computer.setup", onFrame);
  source.addEventListener("stream_reset", onFrame);
  return () => source.close();
}
