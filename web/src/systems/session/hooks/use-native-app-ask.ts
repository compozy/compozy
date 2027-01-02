import type { PermissionRequest } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { nativeAppGrantsOptions } from "@/systems/native-apps/lib/query-options";

import { resolveRegisteredToolName } from "../lib/tool-labels";

const PHRASES: Record<string, typeof m.transcript_cards_open_app> = {
  compozy__native_app_open: m.transcript_cards_open_app,
  compozy__native_app_act: m.transcript_cards_control_app,
  compozy__native_app_snapshot: m.transcript_cards_read_app,
  compozy__native_app_windows: m.transcript_cards_read_app,
};

/**
 * What an agent asks to do with a desktop app, with the name of the app. The request holds only the
 * app ID. The list of permissions of its profile holds the name, and the ID stays when it has none.
 */
export function useNativeAppAsk(
  { toolId, toolName, toolInput }: PermissionRequest,
  profile: string | undefined,
  computerId: ComputerId
): string | null {
  const locale = useLocale();
  const tool = resolveRegisteredToolName(toolId ?? toolName);
  const phrase = Object.hasOwn(PHRASES, tool) ? PHRASES[tool] : undefined;
  const appId = typeof toolInput.app_id === "string" ? toolInput.app_id : "";
  const asks = phrase !== undefined && appId !== "";
  const { data } = useQuery({
    ...nativeAppGrantsOptions(profile ?? ""),
    enabled: asks && Boolean(profile) && !isRemoteComputerId(computerId),
  });
  if (!phrase || !appId) return null;
  const app = data?.find(grant => grant.app_id === appId)?.display_name || appId;
  return phrase({ app }, { locale });
}
