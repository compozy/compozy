import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/notifications";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type {
  AttentionNotifications,
  AcknowledgeAttentionRequest,
  AttentionNotificationScope,
} from "../types";

export class NotificationsApiError extends Error {
  constructor(
    message: string,
    public readonly status: number
  ) {
    super(message);
    this.name = "NotificationsApiError";
  }
}

export async function listAttentionNotifications(
  profile: string,
  signal?: AbortSignal,
  bellPage?: number
): Promise<AttentionNotifications> {
  const { data, error, response } = await apiClient.GET("/api/notifications/attention", {
    params: {
      query: {
        profile,
        receipt_profile: profile,
        ...(bellPage === undefined ? {} : { bell_page: bellPage }),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new NotificationsApiError(
      defaultApiErrorMessage(
        m.notifications_load_failed({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.notifications_load_failed({}, { locale: getLocale() })
  );
}

export async function acknowledgeAttentionNotifications(
  scope: AttentionNotificationScope,
  body: AcknowledgeAttentionRequest,
  signal?: AbortSignal
): Promise<void> {
  const { error, response } = await apiClient.POST("/api/notifications/attention/acknowledge", {
    params: { query: scope },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new NotificationsApiError(
      defaultApiErrorMessage(
        m.notifications_clear_failed({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
}
