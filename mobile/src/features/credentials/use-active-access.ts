import { useCallback, useRef, useState } from "react";

import { decodeBase64Url } from "compozy-bridge/src/approval-key";

import { parseRequestSubject } from "@/data/credential-subject";
import type { CredentialGrant, CredentialsApi } from "@/data/credentials";
import { haptic } from "@/lib/haptics";

import { useCredentialSnapshot, useCredentials } from "./credentials-context";
import { revokeFailed } from "./revoke-failed";

export interface AccessEntry {
  key: string;
  computerId: string;
  computerName: string;
  grant: CredentialGrant;
  /** Null when the computer did not give the request of this access. */
  session: string | null;
  revoking: boolean;
}

export interface ActiveAccess {
  /** Null until the first answer. */
  entries: readonly AccessEntry[] | null;
  /** The computers that did not answer. Access there can still be open. */
  unread: readonly string[];
}

type Loaded = Omit<AccessEntry, "revoking">;

async function sessionName(
  api: CredentialsApi,
  computerId: string,
  requestId: string
): Promise<string | null> {
  const { subject } = await api.request(computerId, requestId);
  return subject ? (parseRequestSubject(decodeBase64Url(subject))?.session.name ?? null) : null;
}

/** The access that can still be used on every computer that answers. */
export function useActiveAccess() {
  const { api } = useCredentials();
  const { computers } = useCredentialSnapshot();
  const [loaded, setLoaded] = useState<{ entries: Loaded[]; unread: string[] } | null>(null);
  const [revoking, setRevoking] = useState<string | null>(null);
  const latest = useRef(0);
  // An access names its session only through its request, and that request never changes.
  const names = useRef(new Map<string, string | null>());
  const targets = JSON.stringify(
    computers.filter(({ supported }) => supported).map(({ id, name, online }) => [id, name, online])
  );

  const load = useCallback(async () => {
    latest.current += 1;
    const call = latest.current;
    const unread: string[] = [];
    const lists = await Promise.all(
      (JSON.parse(targets) as [string, string, boolean][]).map(
        async ([computerId, computerName, online]) => {
          if (!online) {
            unread.push(computerName);
            return [];
          }
          try {
            const grants = await api.grants(computerId);
            return await Promise.all(
              grants.map(async (grant): Promise<Loaded> => {
                const key = `${computerId}/${grant.grant_id}`;
                if (!names.current.has(key)) {
                  const name = await sessionName(api, computerId, grant.request_id).catch(
                    () => undefined
                  );
                  if (name !== undefined) names.current.set(key, name);
                }
                return {
                  key,
                  computerId,
                  computerName,
                  grant,
                  session: names.current.get(key) ?? null,
                };
              })
            );
          } catch {
            unread.push(computerName);
            return [];
          }
        }
      )
    );
    if (call === latest.current) setLoaded({ entries: lists.flat(), unread });
  }, [api, targets]);

  const revoke = useCallback(
    async ({ key, computerId, computerName, grant }: AccessEntry) => {
      setRevoking(key);
      try {
        await api.revoke(computerId, grant.grant_id);
        haptic("success");
      } catch {
        haptic("error");
        revokeFailed(computerName);
      }
      // The list also shows a revoke that worked when its answer got lost.
      await load();
      setRevoking(null);
    },
    [api, load]
  );

  const access: ActiveAccess = {
    entries: loaded?.entries.map(entry => ({ ...entry, revoking: entry.key === revoking })) ?? null,
    unread: loaded?.unread ?? [],
  };
  return { access, load, revoke };
}
