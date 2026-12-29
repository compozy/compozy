import type { ComponentProps } from "react";
import { Cpu, Laptop, Monitor, ServerIcon, Smartphone, Terminal } from "@compozy/ui/icons";

import { cn, KindIcon, type KindIconSize, type KindIconTone } from "@compozy/ui";

import { normalizeComputerDevice } from "../lib/computer-device";
import type { ComputerIconKind, ComputerPlatform, DeviceKind } from "../lib/remote-computers-types";
import { ComputerIcon } from "./computer-icon";

export interface ComputerPlatformIconProps extends Omit<ComponentProps<"span">, "children"> {
  platform?: ComputerPlatform;
  /** The machine of the computer, or a sign for its platform when the machine is unknown. */
  iconKind?: ComputerIconKind;
  /** The kind of an account device, such as a phone. It is not a machine. */
  deviceKind?: DeviceKind;
  /** `lg` is for the header of one computer. A platform sign stays `md` there. */
  size?: KindIconSize | "lg";
  tone?: KindIconTone;
}

/** Pixels of a machine drawing. Below 16 it is not clear, so that is the smallest. */
const MACHINE_SIZE: Readonly<Record<KindIconSize | "lg", number>> = {
  xs: 16,
  sm: 16,
  md: 20,
  lg: 32,
};

function resolveGlyph({
  platform,
  iconKind,
  deviceKind,
}: Pick<ComputerPlatformIconProps, "platform" | "iconKind" | "deviceKind">) {
  if (deviceKind === "browser" || deviceKind === "mobile") return Smartphone;
  if (deviceKind === "cli") return Terminal;
  if (deviceKind === "desktop") return Laptop;

  if (iconKind === "laptop") return Laptop;
  if (iconKind === "desktop") return Monitor;
  if (iconKind === "gpu") return Cpu;
  if (iconKind === "windows") return Monitor;
  if (iconKind === "linux") return ServerIcon;

  if (platform === "darwin_arm64" || platform === "darwin_x86_64") return Laptop;
  if (platform === "windows_x86_64") return Monitor;
  return ServerIcon;
}

/**
 * Consistent hardware/device icon across Computers list, Details header,
 * Run on picker, Account devices, and Phone browser switcher. A known machine
 * has its drawing. An older computer has a plain sign for its platform.
 */
export function ComputerPlatformIcon({
  platform,
  iconKind,
  deviceKind,
  size = "sm",
  tone = "muted",
  className,
  ...props
}: ComputerPlatformIconProps) {
  const machine = deviceKind ? null : normalizeComputerDevice(iconKind);
  if (machine) {
    return (
      <KindIcon
        aria-hidden="true"
        className={cn(className, "min-h-4 min-w-4", size === "lg" && "size-8")}
        glyph={<ComputerIcon device={machine} size={MACHINE_SIZE[size]} />}
        size={size === "lg" ? "md" : size}
        tone={tone}
        {...props}
      />
    );
  }
  const glyph = resolveGlyph({ platform, iconKind, deviceKind });
  return (
    <KindIcon
      aria-hidden="true"
      className={className}
      icon={glyph}
      size={size === "lg" ? "md" : size}
      tone={tone}
      {...props}
    />
  );
}
