import { useWindowQuery } from "@/hooks/use-window-query";

import {
  providerDetailOptions,
  providerListOptions,
  type ProviderDetailOptionsArgs,
  type ProviderListOptionsArgs,
} from "../lib/query-options";

export function useProviders(args?: ProviderListOptionsArgs) {
  return useWindowQuery(providerListOptions(args));
}

export function useProvider(args: ProviderDetailOptionsArgs) {
  return useWindowQuery(providerDetailOptions(args));
}
