/**
 * The eight machines for a size below 24 px. They have the shape and the main color of the large
 * drawings on a box of 16 by 16, and only the details that a person can see at that size. The
 * bodies are light, so they also stand out on a dark surface, where the outline does not show.
 */
import type { MachineProps } from "./machine";
import { FAN, GLASS, LAMP, METAL, OFF, ROSE, SCREEN, SKY, SLATE } from "./palette";

const lamp = (on: boolean) => (on ? LAMP : OFF.lamp);

export function SmallMacBook({ on }: MachineProps) {
  return (
    <>
      <rect
        fill={on ? SCREEN.violet : OFF.screen}
        height="8.5"
        rx="1.2"
        width="11"
        x="2.5"
        y="2.5"
      />
      {on ? (
        <path d="M3 8.6c2.2-3 4.2 1 6.2-1S12 5.4 13 5.8v4.7H3Z" fill={SCREEN.peach} stroke="none" />
      ) : null}
      <path d="M.5 11h15v.8c0 1-.7 1.7-1.7 1.7H2.2c-1 0-1.7-.7-1.7-1.7Z" fill={METAL.base} />
    </>
  );
}

export function SmallMacStudio({ on }: MachineProps) {
  return (
    <>
      <rect fill={METAL.base} height="10.5" rx="2.4" width="14" x="1" y="2.5" />
      <path
        d="M1.5 5.4C1.5 3.8 2.4 3 3.6 3h8.8c1.2 0 2.1.8 2.1 2.4Z"
        fill={METAL.light}
        stroke="none"
      />
      <path d="M4.5 8.2v2M7.5 8.2v2" strokeWidth="1.4" />
      <circle cx="11.9" cy="9.2" fill={lamp(on)} r="1.1" stroke="none" />
    </>
  );
}

export function SmallMacMini({ on }: MachineProps) {
  return (
    <>
      <path d="M3.6 5.5h8.8L15 9.2H1Z" fill={METAL.light} />
      <rect fill={METAL.base} height="4.3" rx="1.2" width="14" x="1" y="8.7" />
      <path d="M3.8 10.9h3" strokeWidth="1.2" />
      <circle cx="12" cy="10.9" fill={lamp(on)} r=".9" stroke="none" />
    </>
  );
}

export function SmallIMac({ on }: MachineProps) {
  return (
    <>
      <path d="M6.3 10.5h3.4l.5 3H5.8Z" fill={ROSE.shade} />
      <path d="M4.3 14h7.4" strokeWidth="1.8" />
      <path d="M4.6 13.9h6.8" stroke={ROSE.light} strokeWidth=".9" />
      <rect fill={ROSE.base} height="10" rx="1.3" width="14" x="1" y="1" />
      <rect
        fill={on ? SCREEN.sea : OFF.screen}
        height="6"
        rx=".4"
        stroke="none"
        width="12"
        x="2"
        y="2"
      />
      {on ? (
        <path
          d="M2 6.6c2.2-2.4 4 .6 6.4-.8S11.8 3.4 14 4.3V8H2Z"
          fill={SCREEN.leaf}
          stroke="none"
        />
      ) : null}
    </>
  );
}

export function SmallPcLaptop({ on }: MachineProps) {
  return (
    <>
      <rect fill={SLATE.light} height="8" rx=".8" width="10.5" x="2.75" y="1" />
      <rect
        fill={on ? SCREEN.night : OFF.screen}
        height="5.4"
        stroke="none"
        width="7.9"
        x="4.05"
        y="2.3"
      />
      {on ? (
        <path d="m5.4 3.6 1.4 1.3-1.4 1.3M8.2 6.3h2.2" fill="none" stroke={SCREEN.text} />
      ) : null}
      <path d="M3 9.2h10l2.3 4.4a.6.6 0 0 1-.5.9H1.2a.6.6 0 0 1-.5-.9Z" fill={SLATE.light} />
      <path d="M4 11.1h8M3.4 12.8h9.2" stroke={SLATE.deep} strokeWidth=".9" />
    </>
  );
}

export function SmallPcTower({ on }: MachineProps) {
  const fan = on ? FAN : OFF.lamp;
  return (
    <>
      <rect fill={SLATE.light} height="14" rx="1.2" width="11" x="2.5" y="1" />
      <rect fill={GLASS} height="11.4" rx=".5" stroke="none" width="5.8" x="6.7" y="2.3" />
      <g fill="none" stroke={fan} strokeWidth="1.2">
        <circle cx="9.6" cy="5.2" r="1.7" />
        <circle cx="9.6" cy="10.8" r="1.7" />
      </g>
      <circle cx="4.7" cy="3.9" fill={lamp(on)} r=".9" stroke="none" />
      <path d="M4 9.2h1.4M4 11.6h1.4" stroke={SLATE.deep} />
    </>
  );
}

const UNITS = [2.3, 6.4, 10.5];

export function SmallServerRack({ on }: MachineProps) {
  return (
    <>
      <rect fill={SLATE.shade} height="14" rx="1.2" width="13" x="1.5" y="1" />
      {UNITS.map(y => (
        <g key={y} stroke="none">
          <rect fill={METAL.base} height="3.2" rx=".4" width="10.4" x="2.8" y={y} />
          <circle cx="4.7" cy={y + 1.6} fill={lamp(on)} r=".95" />
          <rect fill={SLATE.shade} height="1.1" rx=".5" width="4.6" x="7.2" y={y + 1.05} />
        </g>
      ))}
    </>
  );
}

export function SmallCloudServer({ on }: MachineProps) {
  return (
    <>
      <path
        d="M4.2 10.6C2.1 10.6.6 9.3.6 7.5c0-1.6 1.1-2.8 2.7-3C3.7 2.4 5.4.9 7.6.9c1.9 0 3.4 1.1 4.1 2.7 2.1-.1 3.7 1.5 3.7 3.5s-1.6 3.5-3.7 3.5Z"
        fill={SKY.base}
      />
      <rect fill={METAL.base} height="5.6" rx="1" width="9.6" x="3.2" y="9" />
      <circle cx="5.6" cy="11.8" fill={lamp(on)} r="1" stroke="none" />
      <path d="M8.2 11.8h2.6" stroke={SLATE.shade} strokeWidth="1.2" />
    </>
  );
}
