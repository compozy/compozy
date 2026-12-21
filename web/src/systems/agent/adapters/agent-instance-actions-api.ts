import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { apiBaseUrl, clientID, computerApiPath, daemonFetch } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

import type {
  AgentInstanceCheckResponse,
  AgentInstanceProposalDisposition,
  RequiredReadSpec,
} from "../types";
import type { AgentInstanceRef } from "./agent-instance-api";
import { AgentInstanceApiError } from "./agent-instance-error";

async function postInstanceAction<T>(
  ref: AgentInstanceRef,
  suffix: string,
  body: unknown,
  fallback: string,
  computerId?: ComputerId
): Promise<T> {
  const query = new URLSearchParams({ profile: ref.profile_name });
  const path = `/api/agent-instances/${encodeURIComponent(ref.id)}${suffix}?${query}`;
  const response = await daemonFetch(new URL(computerApiPath(computerId, path), apiBaseUrl), {
    method: "POST",
    headers: {
      "X-Compozy-Client-ID": clientID,
      "Content-Type": "application/json",
    },
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    const parsed = (await response.json().catch(() => null)) as {
      code?: string;
      message?: string;
      error?: string;
    } | null;
    throw new AgentInstanceApiError(
      parsed?.message ?? parsed?.error ?? `${fallback}: ${response.status}`,
      response.status,
      parsed?.code
    );
  }
  return (await response.json()) as T;
}

export function dismissAgentInstanceProposal(
  ref: AgentInstanceRef,
  reportId: string,
  proposal: number,
  computerId?: ComputerId
) {
  return postInstanceAction<{ disposition: AgentInstanceProposalDisposition }>(
    ref,
    `/reports/${encodeURIComponent(reportId)}/dismiss`,
    { proposal },
    m.agent_couldnt_dismiss_this_proposal({}, { locale: getLocale() }),
    computerId
  );
}

export function snoozeAgentInstanceProposal(
  ref: AgentInstanceRef,
  reportId: string,
  proposal: number,
  until: string,
  computerId?: ComputerId
) {
  return postInstanceAction<{ disposition: AgentInstanceProposalDisposition }>(
    ref,
    `/reports/${encodeURIComponent(reportId)}/snooze`,
    { proposal, until },
    m.agent_couldnt_snooze_this_proposal({}, { locale: getLocale() }),
    computerId
  );
}

export function unsnoozeAgentInstanceProposal(
  ref: AgentInstanceRef,
  reportId: string,
  proposal: number,
  computerId?: ComputerId
) {
  return postInstanceAction<{ cleared: boolean }>(
    ref,
    `/reports/${encodeURIComponent(reportId)}/unsnooze`,
    { proposal },
    m.agent_couldnt_unsnooze_this_proposal({}, { locale: getLocale() }),
    computerId
  );
}

export interface RunReadPreviewParams {
  instruction?: string | null;
  required_reads?: RequiredReadSpec[];
}

export function runAgentInstanceReadPreview(
  ref: AgentInstanceRef,
  params: RunReadPreviewParams = {},
  computerId?: ComputerId
) {
  return postInstanceAction<AgentInstanceCheckResponse>(
    ref,
    "/check",
    {
      mode: "read_preview",
      ...(params.instruction !== undefined ? { instruction: params.instruction } : {}),
      ...(params.required_reads !== undefined ? { required_reads: params.required_reads } : {}),
    },
    m.agent_couldnt_start_this_read_preview({}, { locale: getLocale() }),
    computerId
  );
}
