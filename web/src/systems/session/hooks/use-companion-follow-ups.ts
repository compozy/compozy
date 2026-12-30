import { useNavigate } from "@tanstack/react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRelativeTick } from "@compozy/ui";
import { useWindowQuery } from "@/hooks/use-window-query";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { invalidateAgentInstances } from "@/systems/agent";
import { changeCompanionFollowUp, type FollowUpTarget } from "../adapters/companion-follow-ups-api";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { followUpsOptions } from "../lib/companion-follow-ups-query-options";
import {
  partitionFollowUps,
  type CompanionFollowUps,
  type FollowUpAction,
} from "../lib/companion-follow-ups";

export function useCompanionFollowUps({
  instance,
  computerId,
  readOnly,
  archived,
}: CompanionScope): CompanionFollowUps {
  const target = { computerId, id: instance?.id ?? "", profile: instance?.profile_name ?? "" };
  const navigate = useNavigate();
  const client = useQueryClient();
  const options = followUpsOptions(target);
  const query = useWindowQuery(options);
  const mutation = useMutation({
    mutationKey: options.queryKey,
    mutationFn: ({ owner, action }: { owner: FollowUpTarget; action: FollowUpAction }) =>
      changeCompanionFollowUp(owner, action),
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
  const next =
    instance?.next_wake?.kind === "check" ? instance.next_wake.at : instance?.next_wake_at;
  return {
    ...partitionFollowUps(query.data ?? [], target.id, now),
    scopeKey: JSON.stringify(options.queryKey),
    readOnly: locked,
    enabled,
    loading: query.isLoading,
    loadFailed: query.isError,
    saveFailed: mutation.isError,
    busy: mutation.isPending,
    onOpenMessage: (id, search) => void navigate({ to: "/session/$id", params: { id }, search }),
    remoteComputer: isRemoteComputerId(computerId) ? computerId : undefined,
    nextCheckAt:
      enabled &&
      instance?.checks_enabled &&
      instance.state === "active" &&
      next &&
      Date.parse(next) > now
        ? next
        : undefined,
    onRetry: () => void query.refetch(),
    onAction: async action => {
      if (locked || mutation.isPending || client.isMutating({ mutationKey: options.queryKey }))
        return false;
      try {
        await mutation.mutateAsync({ owner: target, action });
        return true;
      } catch {
        return false;
      }
    },
  };
}
