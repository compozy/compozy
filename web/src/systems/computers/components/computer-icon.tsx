/**
 * The drawn icon of one machine. It is the same on the map, in the lists and in the settings, so
 * the owner knows a computer by its shape. The name always stands beside it, so it has no words.
 */
import type { ComponentType, CSSProperties } from "react";

import { cn } from "@compozy/ui";

import type { ComputerDevice } from "../lib/computer-device";
import { IMac, MacBook, MacMini, MacStudio } from "./machines/apple";
import type { MachineProps } from "./machines/machine";
import { CloudServer, PcLaptop, PcTower, ServerRack } from "./machines/others";
import { INK } from "./machines/palette";
import {
  SmallCloudServer,
  SmallIMac,
  SmallMacBook,
  SmallMacMini,
  SmallMacStudio,
  SmallPcLaptop,
  SmallPcTower,
  SmallServerRack,
} from "./machines/small";

interface Drawings {
  large: ComponentType<MachineProps>;
  small: ComponentType<MachineProps>;
}

const MACHINES: Readonly<Record<ComputerDevice, Drawings>> = {
  macbook: { large: MacBook, small: SmallMacBook },
  "mac-studio": { large: MacStudio, small: SmallMacStudio },
  "mac-mini": { large: MacMini, small: SmallMacMini },
  imac: { large: IMac, small: SmallIMac },
  "pc-laptop": { large: PcLaptop, small: SmallPcLaptop },
  "pc-tower": { large: PcTower, small: SmallPcTower },
  server: { large: ServerRack, small: SmallServerRack },
  cloud: { large: CloudServer, small: SmallCloudServer },
};

/** The large drawing keeps its details from this size, in pixels. */
const LARGE_FROM = 24;

const FORM = {
  large: { box: "0 0 48 48", outline: 2.6 },
  small: { box: "0 0 16 16", outline: 1 },
} as const;

export interface ComputerIconProps {
  device: ComputerDevice;
  size: number;
  /** The computer does not answer: no power and no strong color. */
  dim?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function ComputerIcon({ device, size, dim = false, className, style }: ComputerIconProps) {
  const form = size < LARGE_FROM ? "small" : "large";
  const Machine = MACHINES[device][form];
  return (
    <svg
      aria-hidden="true"
      className={cn("shrink-0", dim && "opacity-70 saturate-50", className)}
      data-device={device}
      data-slot="computer-icon"
      height={size}
      stroke={INK}
      strokeLinecap="round"
      strokeLinejoin="round"
      strokeWidth={FORM[form].outline}
      style={style}
      viewBox={FORM[form].box}
      width={size}
    >
      <Machine on={!dim} />
    </svg>
  );
}
