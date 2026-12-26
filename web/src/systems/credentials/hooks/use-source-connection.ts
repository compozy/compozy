import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import {
  checkCredentialSource,
  connectCredentialSource,
  disconnectCredentialSource,
} from "../adapters/credentials-api";
import { credentialKeysFor } from "../lib/query-keys";
import { credentialSourceOptions } from "../lib/query-options";
import { changeSource, type SourceChange } from "../lib/source-change";
import { sourceStatus } from "../lib/source-status";

const revisionOf = (state: { source: { revision: string } | null } | undefined) =>
  state?.source?.revision ?? "";

/** The connection of a profile with 1Password, and each change that a person can make to it. */
export function useSourceConnection(computerId: ComputerId, profile: string) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const keys = credentialKeysFor(computerId);
  const read = credentialSourceOptions(computerId, profile, true);
  const { data, error, refetch } = useQuery(read);
  // Only the answer of a connect says that the token can also write.
  const [writableRevision, setWritableRevision] = useState<string | null>(null);

  const readRevision = async () => {
    // A read that began before the change would show the old revision.
    await queryClient.cancelQueries({ queryKey: keys.source(profile) });
    return revisionOf(await queryClient.fetchQuery({ ...read, staleTime: 0, retry: false }));
  };
  const change = async (send: () => Promise<void>, failed: string): Promise<SourceChange> => {
    const result = await changeSource({ send, before: revisionOf(data), readRevision, failed });
    // A connection also decides about the devices, the open requests and the active access.
    await queryClient.invalidateQueries({ queryKey: keys.all });
    return result;
  };

  const check = useMutation({
    mutationFn: () => checkCredentialSource(computerId, profile),
    // The daemon also saves a failed check, so the connection itself says what is wrong.
    onSettled: () => queryClient.invalidateQueries({ queryKey: keys.source(profile) }),
  });

  return {
    source: data?.source ?? null,
    status: sourceStatus(data, error),
    canWrite: writableRevision !== null && writableRevision === data?.source?.revision,
    reread: () => void refetch(),
    check: { run: () => check.mutate(), isPending: check.isPending, error: check.error },
    /** Not a mutation: the mutation cache would keep the token. */
    connect: (token: string, resetApprovers: boolean) =>
      change(
        async () => {
          const saved = await connectCredentialSource(computerId, profile, token, resetApprovers);
          setWritableRevision(
            saved.warnings.includes("write_permission") ? saved.source.revision : null
          );
        },
        m.credentials_connect_failed({}, { locale })
      ),
    disconnect: () =>
      change(
        () => disconnectCredentialSource(computerId, profile),
        m.credentials_disconnect_failed({}, { locale })
      ),
  };
}

export type SourceConnection = ReturnType<typeof useSourceConnection>;
