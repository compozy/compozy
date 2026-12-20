import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/profiles";
import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type {
  ArchiveProfilePlan,
  ArchiveProfileResult,
  CreateProfileParams,
  DeleteProfilePlan,
  DeleteProfileResult,
  ProfileOperation,
  ProfilePayload,
  ProfileSelectionParams,
  ProfileSelectionPayload,
  ProfileSelectionResult,
  RenameProfilePlan,
  RenameProfileParams,
  RenameProfileResult,
  UnarchiveProfileResult,
  UpdateProfileParams,
} from "../types";

/**
 * Carries the daemon's stable machine code alongside the message.
 *
 * Every profile refusal is typed (`profile_plan_stale`, `profile_owns_work`,
 * `profile_name_taken`, …), and the dialogs branch on the code
 * rather than on prose, so the message stays free to change.
 */
export class ProfileApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code: string,
    public readonly action: string
  ) {
    super(message);
    this.name = "ProfileApiError";
  }
}

interface ProfileErrorEnvelope {
  error?: { code?: string; message?: string; action?: string };
}

function profileError(fallback: string, response: Response, error: unknown): ProfileApiError {
  const envelope = (error ?? {}) as ProfileErrorEnvelope;
  const message = envelope.error?.message?.trim();
  return new ProfileApiError(
    message && message !== "" ? message : defaultApiErrorMessage(fallback, response, error),
    response.status,
    envelope.error?.code?.trim() ?? "",
    envelope.error?.action?.trim() ?? ""
  );
}

export async function fetchProfiles(
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<ProfilePayload[]> {
  const client = isRemoteComputerId(computerId) ? apiClientFor(computerId) : apiClient;
  const { data, error, response } = await client.GET("/api/profiles", { signal });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_load_profiles({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_load_profiles({}, { locale: getLocale() })
  );
}

export async function fetchProfile(name: string, signal?: AbortSignal): Promise<ProfilePayload> {
  const { data, error, response } = await apiClient.GET("/api/profiles/{name}", {
    params: { path: { name } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_load_profile({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_load_profile({ name }, { locale: getLocale() })
  );
}

export async function createProfile(
  params: CreateProfileParams,
  signal?: AbortSignal
): Promise<ProfilePayload> {
  const { data, error, response } = await apiClient.POST("/api/profiles", {
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_create_the_profile({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_create_the_profile({}, { locale: getLocale() })
  );
}

export async function updateProfileIdentity(
  name: string,
  params: UpdateProfileParams,
  signal?: AbortSignal
): Promise<ProfilePayload> {
  const { data, error, response } = await apiClient.PATCH("/api/profiles/{name}", {
    params: { path: { name } },
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_update({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_update({ name }, { locale: getLocale() })
  );
}

export async function fetchRenamePlan(
  name: string,
  newName: string,
  signal?: AbortSignal
): Promise<RenameProfilePlan> {
  const { data, error, response } = await apiClient.GET("/api/profiles/{name}/rename-plan", {
    params: { path: { name }, query: { new_name: newName } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_plan_the_rename_of({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_plan_the_rename_of({ name }, { locale: getLocale() })
  );
}

export async function renameProfile(
  name: string,
  body: RenameProfileParams,
  signal?: AbortSignal
): Promise<RenameProfileResult> {
  const { data, error, response } = await apiClient.POST("/api/profiles/{name}/rename", {
    params: { path: { name } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_rename({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_rename({ name }, { locale: getLocale() })
  );
}

export async function fetchArchivePlan(
  name: string,
  signal?: AbortSignal
): Promise<ArchiveProfilePlan> {
  const { data, error, response } = await apiClient.GET("/api/profiles/{name}/archive-plan", {
    params: { path: { name } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_plan_the_archive_of({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_plan_the_archive_of({ name }, { locale: getLocale() })
  );
}

export async function archiveProfile(
  name: string,
  planRevision: string,
  signal?: AbortSignal
): Promise<ArchiveProfileResult> {
  const { data, error, response } = await apiClient.POST("/api/profiles/{name}/archive", {
    params: { path: { name } },
    body: { plan_revision: planRevision },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_archive({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_archive({ name }, { locale: getLocale() })
  );
}

export async function unarchiveProfile(
  name: string,
  signal?: AbortSignal
): Promise<UnarchiveProfileResult> {
  const { data, error, response } = await apiClient.POST("/api/profiles/{name}/unarchive", {
    params: { path: { name } },
    body: {},
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_unarchive({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_unarchive({ name }, { locale: getLocale() })
  );
}

export async function fetchDeletePlan(
  name: string,
  signal?: AbortSignal
): Promise<DeleteProfilePlan> {
  const { data, error, response } = await apiClient.GET("/api/profiles/{name}/delete-plan", {
    params: { path: { name } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_plan_the_deletion_of({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_plan_the_deletion_of({ name }, { locale: getLocale() })
  );
}

export async function deleteProfile(
  name: string,
  planRevision: string,
  signal?: AbortSignal
): Promise<DeleteProfileResult> {
  const { data, error, response } = await apiClient.DELETE("/api/profiles/{name}", {
    params: { path: { name }, query: { plan_revision: planRevision } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_delete({ name }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_delete({ name }, { locale: getLocale() })
  );
}

/** The full project → profile map that Settings inspects. */
export async function fetchProfileSelections(
  signal?: AbortSignal
): Promise<ProfileSelectionPayload[]> {
  const { data, error, response } = await apiClient.GET("/api/profiles/selection", { signal });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_load_the_profile_selection_map({}, { locale: getLocale() }),
      response,
      error
    );
  }
  const payload = requireResponseData(
    data,
    response,
    m.profiles_failed_to_load_the_profile_selection_map({}, { locale: getLocale() })
  );
  return Array.isArray(payload) ? payload : [payload];
}

/**
 * The remembered Global choice. Legacy per-workspace slots may still be stored,
 * but selection is one machine-wide choice, so only the Global row is read.
 */
export async function fetchProfileSelection(
  signal?: AbortSignal
): Promise<ProfileSelectionPayload> {
  const selections = await fetchProfileSelections(signal);
  const match = selections.find(row => row.scope === "global");
  return match ?? { scope: "global", profile: "default" };
}

export async function putProfileSelection(
  params: ProfileSelectionParams,
  signal?: AbortSignal
): Promise<ProfileSelectionResult> {
  const { data, error, response } = await apiClient.PUT("/api/profiles/selection", {
    body: params,
    // The optimistic view can be visible just before a reload replaces this document.
    keepalive: true,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_remember_the_profile({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_remember_the_profile({}, { locale: getLocale() })
  );
}

export async function fetchProfileOperations(signal?: AbortSignal): Promise<ProfileOperation[]> {
  const { data, error, response } = await apiClient.GET("/api/profiles/ops", { signal });
  if (apiRequestFailed(response, error)) {
    throw profileError(
      m.profiles_failed_to_load_profile_operations({}, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.profiles_failed_to_load_profile_operations({}, { locale: getLocale() })
  );
}
