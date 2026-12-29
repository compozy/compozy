/**
 * The drawn icon of one machine. It is the same on the map, in the panel and in the pager, so the
 * owner knows a computer by its shape. The name always stands beside it, so it has no words.
 */
import type { ComponentType, CSSProperties } from "react";

import { cn } from "@compozy/ui";

import type { ComputerDevice } from "../contract";
import { IMac, MacBook, MacMini, MacStudio } from "./apple";
import type { MachineProps } from "./machine";
import { CloudServer, PcLaptop, PcTower, ServerRack } from "./others";
import { INK } from "./palette";

const MACHINES: Readonly<Record<ComputerDevice, ComponentType<MachineProps>>> = {
  macbook: MacBook,
  "mac-studio": MacStudio,
  "mac-mini": MacMini,
  imac: IMac,
  "pc-laptop": PcLaptop,
  "pc-tower": PcTower,
  server: ServerRack,
  cloud: CloudServer,
};

const OUTLINE = 2.6;

export interface ComputerIconProps {
  device: ComputerDevice;
  size: number;
  /** The computer does not answer: no power and no strong color. */
  dim?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function ComputerIcon({ device, size, dim = false, className, style }: ComputerIconProps) {
  const Machine = MACHINES[device];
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
      strokeWidth={OUTLINE}
      style={style}
      viewBox="0 0 48 48"
      width={size}
    >
      <Machine on={!dim} />
    </svg>
  );
}
