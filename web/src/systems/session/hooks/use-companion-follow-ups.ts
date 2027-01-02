import { useNavigate } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useRelativeTick } from "@compozy/ui";
import { useWindowQuery } from "@/hooks/use-window-query";
import { createClientId } from "@/lib/client-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { agentDayCardsOptions, invalidateAgentInstances } from "@/systems/agent";
import { changeCompanionFollowUp, type FollowUpTarget } from "../adapters/companion-follow-ups-api";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { followUpsOptions } from "../lib/companion-follow-ups-query-options";
import { companionNextCheckAt } from "../lib/companion-next-check";
import {
  partitionFollowUps,
  type CompanionFollowUps,
  type FollowUpAction,
  type FollowUpItem,
} from "../lib/companion-follow-ups";
import { FollowUpSaveError, followUpSaveFailure } from "../lib/follow-up-save";
import { setsTerms, termsConflict } from "../lib/follow-up-terms";

interface FollowUpSave {
  owner: FollowUpTarget;
  action: FollowUpAction;
  /** The item that was on the screen. */
  seen?: FollowUpItem;
  /** Only an Add has a key. */
  requestId?: string;
  /** An earlier attempt with this key has no known result. */
  uncertain: boolean;
}

interface OpenAdd {
  requestId: string;
  uncertain: boolean;
}

/**
 * Each Add that the computer did not save yet, by its list and its content. An equal Add repeats
 * the key, and the computer answers with the same item. Only the saved item of a key removes that
 * key: a refusal can come from a gateway, or after an attempt that worked. The keys outlive the
 * panel, which can close before.
 */
const openAdds = new Map<string, OpenAdd>();

function openAdd(key: string): OpenAdd {
  const add = openAdds.get(key) ?? { requestId: createClientId(), uncertain: false };
  openAdds.set(key, add);
  return add;
}

const NO_INSTANCE = { id: "", profile_name: "" };

async function saveFollowUp(client: QueryClient, { owner, action, seen, requestId }: FollowUpSave) {
  if (action.type === "update" && seen && setsTerms(action.body)) {
    const rows = await client.fetchQuery({ ...followUpsOptions(owner), staleTime: 0 });
    const now = rows.find(row => row.id === action.id);
    if (now && termsConflict(seen, now, action.body)) throw new FollowUpSaveError("changed");
  }
  return changeCompanionFollowUp(
    owner,
    action.type === "add"
      ? { type: "add", body: { ...action.body, request_id: requestId } }
      : action
  );
}

/**
 * Each row of a computer with the answer rules names what it expects. Without rows, the day cards
 * tell: they came in the same version, and the panel already reads them.
 */
function useAnswerRules(
  { instance, computerId }: CompanionScope,
  rows: readonly FollowUpItem[] | undefined
): boolean | undefined {
  const { data } = useQuery({
    ...agentDayCardsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: false,
  });
  if (!isRemoteComputerId(computerId)) return true;
  if (rows?.length) return rows.some(row => Boolean(row.expects));
  return data === undefined ? undefined : data !== null;
}

export function useCompanionFollowUps(scope: CompanionScope): CompanionFollowUps {
  const { instance, computerId, readOnly, archived } = scope;
  const target = { computerId, id: instance?.id ?? "", profile: instance?.profile_name ?? "" };
  const navigate = useNavigate();
  const client = useQueryClient();
  const options = followUpsOptions(target);
  const scopeKey = JSON.stringify(options.queryKey);
  const query = useWindowQuery(options);
  const answerRules = useAnswerRules(scope, query.data);
  const mutation = useMutation({
    mutationKey: options.queryKey,
    mutationFn: (save: FollowUpSave) => saveFollowUp(client, save),
    onSettled: async (_data, _error, { owner, action }) => {
      await Promise.all([
        client.invalidateQueries({ queryKey: followUpsOptions(owner).queryKey }),
        action.type === "toggle" ? invalidateAgentInstances(client, owner.computerId) : undefined,
      ]);
    },
  });
  const now = useRelativeTick(query.data?.map(item => item.due_at).join() ?? "");
  const locked = readOnly || archived || !instance;
  const enabled = instance?.follow_ups_enabled ?? true;
  return {
    ...partitionFollowUps(query.data ?? [], target.id, now),
    scopeKey,
    readOnly: locked,
    enabled,
    answerRules,
    loading: query.isLoading,
    loadFailed: query.isError,
    saveFailure: mutation.isError
      ? followUpSaveFailure(mutation.variables.action, mutation.error, mutation.variables.uncertain)
      : null,
    busy: mutation.isPending,
    onOpenMessage: (id, search) => void navigate({ to: "/session/$id", params: { id }, search }),
    remoteComputer: isRemoteComputerId(computerId) ? computerId : undefined,
    nextCheckAt: enabled ? companionNextCheckAt(instance, now) : undefined,
    onRetry: () => void query.refetch(),
    onAction: async action => {
      if (locked || mutation.isPending || client.isMutating({ mutationKey: options.queryKey }))
        return false;
      const key = action.type === "add" ? JSON.stringify([scopeKey, action.body]) : "";
      const add = key ? openAdd(key) : undefined;
      const uncertain = add?.uncertain ?? false;
      const seen =
        action.type === "update" ? query.data?.find(row => row.id === action.id) : undefined;
      try {
        await mutation.mutateAsync({
          owner: target,
          action,
          seen,
          requestId: add?.requestId,
          uncertain,
        });
        openAdds.delete(key);
        return true;
      } catch (error) {
        const failure = followUpSaveFailure(action, error, uncertain);
        // The computer saved the item without its rule, so this key has its result.
        if (failure === "rule_ignored") openAdds.delete(key);
        else if (add && failure === "unknown") add.uncertain = true;
        return false;
      }
    },
  };
}
