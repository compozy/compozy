import { useWindowQuery } from "@/hooks/use-window-query";

import {
  providerModelStatusOptions,
  providerModelsListOptions,
  type ProviderModelStatusOptionsArgs,
  type ProviderModelsListOptionsArgs,
} from "../lib/query-options";

export function useProviderModels(args: ProviderModelsListOptionsArgs) {
  return useWindowQuery(providerModelsListOptions(args));
}

export function useProviderModelStatus(args: ProviderModelStatusOptionsArgs) {
  return useWindowQuery(providerModelStatusOptions(args));
}
