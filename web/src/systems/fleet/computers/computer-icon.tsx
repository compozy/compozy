/**
 * The icon of a computer on the map. The computers system owns the drawings, because its lists and
 * settings show them also. An older computer does not report its machine and has the plain sign of
 * its platform.
 */
import { createElement } from "react";

import { cn } from "@compozy/ui";

import {
  ComputerIcon as MachineIcon,
  type ComputerIconProps as MachineIconProps,
} from "@/systems/computers/components/computer-icon";
import { computerPlatformSign } from "@/systems/computers/lib/computer-platform-sign";

import type { FleetComputer } from "../contract";

export interface ComputerIconProps extends Omit<MachineIconProps, "device"> {
  computer: Pick<FleetComputer, "device" | "platform" | "iconKind">;
}

export function ComputerIcon({ computer, ...props }: ComputerIconProps) {
  const { device } = computer;
  if (device) return <MachineIcon device={device} {...props} />;
  const { size, dim = false, className, style } = props;
  const attributes = {
    "aria-hidden": true,
    "data-slot": "computer-icon",
    className: cn("shrink-0 text-muted-foreground", dim && "opacity-70", className),
    size,
    style,
  };
  return createElement(computerPlatformSign(computer), attributes);
}
