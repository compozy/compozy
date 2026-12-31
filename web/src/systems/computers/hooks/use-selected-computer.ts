import { useState } from "react";

import type { ComputerFixture } from "../lib/remote-computers-types";
import { useComputerProviders, type UseComputerProvidersOptions } from "./use-computer-providers";

/** The computer that the details panel shows, with its providers. */
export function useSelectedComputer(
  computers: readonly ComputerFixture[],
  options: UseComputerProvidersOptions
) {
  const [selectedComputerId, setSelectedComputerId] = useState<string | null>(null);
  const selected = computers.find(item => item.id === selectedComputerId) ?? null;
  const selectedProviders = useComputerProviders(selected, options);
  const selectedComputer: ComputerFixture | null = selected && {
    ...selected,
    providers: selectedProviders.providers,
  };
  return { selectedComputerId, setSelectedComputerId, selectedComputer, selectedProviders };
}
