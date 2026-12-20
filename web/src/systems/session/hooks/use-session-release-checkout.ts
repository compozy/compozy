import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionMoveApiError } from "../adapters/session-move-api";
import {
  releaseCheckout,
  releaseCheckoutStalePreview,
  type SessionReleaseCheckoutPreview,
} from "../adapters/session-release-checkout-api";
import { sessionMoveSizeLabel } from "../lib/session-move-preflight-view";
import {
  invalidateSessionMoveQueries,
  sessionReleasePreviewOptions,
} from "../lib/session-move-query-options";
import type { SessionPayload } from "../types";

export type SessionReleaseCheckoutDialogState =
  | "loading"
  | "clean"
  | "differs"
  | "stale"
  | "in-use"
  | "error";

/**
 * `409 move_checkout_in_use`: another session works in the worktree. The refusal does not name
 * that session, so the dialog says "Another session".
 */
function inUseBy(error: unknown, locale: Locale = getLocale()): string | null {
  return error instanceof SessionMoveApiError && error.code === "move_checkout_in_use"
    ? m.session_actions_another_session_2({}, { locale })
    : null;
}

/**
 * "Remove worktree" on a moved copy (`_uiux.md` S10, US-012): it reads the release preview, sends
 * the digest of the list on screen, and on `409 release_preview_stale` shows the fresh list with
 * the stale note. After the removal the session rereads, so the banner drops the kept-worktree line.
 */
export function useSessionReleaseCheckout(input: {
  session: SessionPayload;
  computerId: ComputerId;
  open: boolean;
  onDone: () => void;
}) {
  const locale = useLocale();

  const { session, computerId } = input;
  const queryClient = useQueryClient();
  const [fresh, setFresh] = useState<SessionReleaseCheckoutPreview | null>(null);
  const preview = useQuery(sessionReleasePreviewOptions(computerId, session.id, input.open));
  const release = useMutation({
    mutationFn: (digest: string) => releaseCheckout(session.id, digest, computerId),
    onSuccess: () => {
      void invalidateSessionMoveQueries(
        queryClient,
        { computerId, sessionId: session.id, workspaceId: session.workspace_id },
        null
      );
      input.onDone();
    },
    onError: error => {
      const stale = releaseCheckoutStalePreview(error);
      if (stale) setFresh(stale);
    },
  });
  const shown = fresh ?? preview.data ?? null;
  const user = inUseBy(release.error, locale) ?? inUseBy(preview.error, locale);
  let state: SessionReleaseCheckoutDialogState = "loading";
  if (user) state = "in-use";
  else if (fresh) state = "stale";
  else if (preview.error || (release.error && !fresh)) state = "error";
  else if (shown) state = shown.differing_count > 0 ? "differs" : "clean";
  const error = release.error ?? preview.error;
  return {
    state,
    preview: shown,
    sizeLabel: shown ? sessionMoveSizeLabel(shown.bytes) : "",
    inUseBy: user,
    error: error instanceof Error ? error.message : null,
    pending: release.isPending,
    confirm: (digest: string) => release.mutate(digest),
  };
}
