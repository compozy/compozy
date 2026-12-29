/**
 * The icon of a computer on the map. The computers system owns the drawings, because its lists and
 * settings show them also. An older computer does not report its machine and has a plain sign.
 */
import { Monitor } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import {
  ComputerIcon as MachineIcon,
  type ComputerIconProps as MachineIconProps,
} from "@/systems/computers/components/computer-icon";

export interface ComputerIconProps extends Omit<MachineIconProps, "device"> {
  device?: MachineIconProps["device"];
}

export function ComputerIcon({ device, ...props }: ComputerIconProps) {
  if (device) return <MachineIcon device={device} {...props} />;
  const { size, dim = false, className, style } = props;
  return (
    <Monitor
      aria-hidden="true"
      className={cn("shrink-0 text-muted-foreground", dim && "opacity-70", className)}
      data-slot="computer-icon"
      size={size}
      style={style}
    />
  );
}
