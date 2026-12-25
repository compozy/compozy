import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/onboarding";
import {
  apiClient,
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { DirectoryBrowseQuery, FSBrowseResponse, OnboardingStatus } from "../types";

export class OnboardingApiError extends Error {
  constructor(
    message: string,
    public readonly status: number
  ) {
    super(message);
    this.name = "OnboardingApiError";
  }
}

export async function fetchOnboardingStatus(signal?: AbortSignal): Promise<OnboardingStatus> {
  const { data, error, response } = await apiClient.GET("/api/onboarding", { signal });
  if (apiRequestFailed(response, error)) {
    throw new OnboardingApiError(
      defaultApiErrorMessage(
        m.onboarding_failed_to_load_onboarding_status({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.onboarding_failed_to_load_onboarding_status({}, { locale: getLocale() })
  ).onboarding;
}

export async function completeOnboarding(signal?: AbortSignal): Promise<OnboardingStatus> {
  const { data, error, response } = await apiClient.POST("/api/onboarding/complete", { signal });
  if (apiRequestFailed(response, error)) {
    throw new OnboardingApiError(
      defaultApiErrorMessage(
        m.onboarding_failed_to_complete_onboarding({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.onboarding_failed_to_complete_onboarding({}, { locale: getLocale() })
  ).onboarding;
}

export async function resetOnboarding(signal?: AbortSignal): Promise<OnboardingStatus> {
  const { data, error, response } = await apiClient.DELETE("/api/onboarding", { signal });
  if (apiRequestFailed(response, error)) {
    throw new OnboardingApiError(
      defaultApiErrorMessage(
        m.onboarding_failed_to_reset_onboarding({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.onboarding_failed_to_reset_onboarding({}, { locale: getLocale() })
  ).onboarding;
}

export async function browseDirectory(
  query: DirectoryBrowseQuery,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<FSBrowseResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/fs/browse", {
    params: {
      query: {
        ...(query.path ? { path: query.path } : {}),
        ...(query.showHidden ? { show_hidden: true } : {}),
        ...(query.dirsOnly ? { dirs_only: true } : {}),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new OnboardingApiError(
      defaultApiErrorMessage(
        m.onboarding_failed_to_browse_directory({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.onboarding_failed_to_browse_directory({}, { locale: getLocale() })
  );
}
