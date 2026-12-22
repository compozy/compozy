import Laptop from "lucide-react-native/icons/laptop";
import Monitor from "lucide-react-native/icons/monitor";
import Server from "lucide-react-native/icons/server";

import type { IconComponent } from "@/components/ui";
import type { ComputerPlatform } from "@/data/types";

/** The glyphs of the desktop app (`web/src/systems/computers`): Mac, Windows, everything else. */
export const PLATFORM_ICON: Record<ComputerPlatform, IconComponent> = {
  darwin: Laptop,
  windows: Monitor,
  linux: Server,
  unknown: Server,
};

export const PLATFORM_LABEL: Record<ComputerPlatform, string | null> = {
  darwin: "macOS",
  linux: "Linux",
  windows: "Windows",
  unknown: null,
};
