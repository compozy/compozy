import { QueryClientProvider, type QueryClient } from "@tanstack/react-query";

import { AgentIdentityProvider } from "@/systems/agent/components/agent-identity-provider";
import { getUnlabeledCatalogDenialStore } from "@/systems/session/lib/session-unlabeled-catalog-denial";

export function Provider({
  children,
  queryClient,
}: {
  children: React.ReactNode;
  queryClient: QueryClient;
}) {
  getUnlabeledCatalogDenialStore(queryClient);
  return (
    <QueryClientProvider client={queryClient}>
      <AgentIdentityProvider>{children}</AgentIdentityProvider>
    </QueryClientProvider>
  );
}
