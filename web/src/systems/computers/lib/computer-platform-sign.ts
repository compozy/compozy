import { Cpu, Laptop, Monitor, ServerIcon } from "@compozy/ui/icons";

import type { ComputerIconKind, ComputerPlatform } from "./remote-computers-types";

export interface PlatformSignSource {
  platform?: ComputerPlatform;
  iconKind?: ComputerIconKind;
}

/** The plain sign of a computer whose machine is unknown, such as one with an older daemon. */
export function computerPlatformSign({ platform, iconKind }: PlatformSignSource) {
  if (iconKind === "laptop") return Laptop;
  if (iconKind === "desktop") return Monitor;
  if (iconKind === "gpu") return Cpu;
  if (iconKind === "windows") return Monitor;
  if (iconKind === "linux") return ServerIcon;

  if (platform === "darwin_arm64" || platform === "darwin_x86_64") return Laptop;
  if (platform === "windows_x86_64") return Monitor;
  return ServerIcon;
}
