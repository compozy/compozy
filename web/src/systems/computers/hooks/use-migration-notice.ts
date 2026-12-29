import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { notifyUser } from "@/lib/user-feedback";

import { dismissMigrationNotice } from "../adapters/migration-notices-api";
import { migrationNoticesOptions } from "../lib/query-options";

/** One upgrade notice of this computer. It stays in the list until the operator dismisses it. */
export function useMigrationNotice(key: string) {
  const queryClient = useQueryClient();
  const options = migrationNoticesOptions();
  const { data } = useQuery(options);
  const dismiss = useMutation({
    mutationFn: () => dismissMigrationNotice(key),
    onSuccess: () => {
      queryClient.setQueryData(options.queryKey, current =>
        current ? { notices: current.notices.filter(item => item.key !== key) } : current
      );
      return queryClient.invalidateQueries({ queryKey: options.queryKey });
    },
    onError: error => notifyUser({ message: error.message, tone: "error" }),
  });
  return {
    notice: data?.notices.find(item => item.key === key) ?? null,
    dismiss: () => dismiss.mutate(),
    dismissing: dismiss.isPending,
  };
}
