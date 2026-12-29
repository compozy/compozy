/** The machines that are not a Mac: two PCs, a rack and a server that lives in the cloud. */
import type { MachineProps } from "./machine";
import { FAN, GLASS, INK, LAMP, METAL, OFF, SCREEN, SKY, SLATE } from "./palette";

export function PcLaptop({ on }: MachineProps) {
  return (
    <>
      <rect fill={SLATE.shade} height="25" rx="2" width="33" x="7.5" y="4.5" />
      <rect
        fill={on ? SCREEN.night : OFF.screen}
        height="17"
        rx=".6"
        stroke="none"
        width="26"
        x="11"
        y="8"
      />
      {on ? (
        <g strokeWidth="2">
          <path d="m13.5 11.5 2.7 2.2-2.7 2.2" fill="none" stroke={SCREEN.text} />
          <path d="M19 16.2h5.5" stroke={SCREEN.text} />
          <path d="M13.8 20.7h11M28.5 20.7h5" stroke={SCREEN.words} />
        </g>
      ) : null}
      <path
        d="M9 29.5h30l6 10.7a2.2 2.2 0 0 1-1.9 3.3H4.9A2.2 2.2 0 0 1 3 40.2Z"
        fill={SLATE.base}
      />
      <g stroke={SLATE.deep} strokeWidth="2.2">
        <path d="M11.5 32.7h3M18 32.7h3M24.5 32.7h3M31 32.7h5" />
        <path d="M10 36.3h4.5M18 36.3h12M33.5 36.3H38" />
      </g>
      <path d="M19.5 39.3h9l.7 2.9H18.8Z" fill={SLATE.light} stroke="none" />
    </>
  );
}

export function PcTower({ on }: MachineProps) {
  const light = on ? FAN : OFF.lamp;
  return (
    <>
      <path d="M9.5 43v2.5M20 43v2.5M37 41v2.5" strokeWidth="3" />
      <path d="M21 5 41.5 3.3V41L21 43.5Z" fill={SLATE.shade} />
      <path d="m24.5 9 13.5-1.2v29.7l-13.5 1.7Z" fill={GLASS} strokeWidth="1.6" />
      <g fill="none" stroke={light} strokeWidth="2.3">
        <ellipse cx="31.2" cy="15.8" rx="4" ry="4.6" />
        <ellipse cx="31.2" cy="29.5" rx="4" ry="4.6" />
      </g>
      <g fill={light} stroke="none">
        <circle cx="31.2" cy="15.8" r="1.3" />
        <circle cx="31.2" cy="29.5" r="1.3" />
      </g>
      <path d="M8.5 5H21v38.5H8.5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2Z" fill={SLATE.base} />
      <path
        d="M7.8 7a.7.7 0 0 1 .7-.7h2v35.9h-2a.7.7 0 0 1-.7-.7Z"
        fill={SLATE.light}
        stroke="none"
      />
      <circle cx="14.5" cy="11.5" fill={on ? LAMP : OFF.lamp} r="2" stroke="none" />
      <path d="M12.5 21h5M12.5 26h5M12.5 31h5M12.5 36h5" stroke={SLATE.deep} strokeWidth="2.2" />
    </>
  );
}

const UNITS = [6.8, 15.8, 24.8, 33.8];

export function ServerRack({ on }: MachineProps) {
  return (
    <>
      <path d="M12 43v2.5M36 43v2.5" strokeWidth="3.4" />
      <rect fill={SLATE.deep} height="41" rx="3" width="36" x="6" y="2.5" />
      {UNITS.map((y, index) => (
        <g key={y}>
          <rect fill={METAL.base} height="6.3" rx="1" stroke="none" width="29" x="9.5" y={y} />
          <path
            d={`M9.5 ${y + 4.5}h29v.8a1 1 0 0 1-1 1h-27a1 1 0 0 1-1-1Z`}
            fill={METAL.shade}
            stroke="none"
          />
          <circle cx="13.3" cy={y + 3} fill={on ? LAMP : OFF.lamp} r="1.5" stroke="none" />
          <path
            d={index % 2 === 0 ? `M19 ${y + 3}h7M30.5 ${y + 3}h4.5` : `M19 ${y + 3}h16`}
            stroke={SLATE.shade}
            strokeWidth="2.2"
          />
        </g>
      ))}
    </>
  );
}

export function CloudServer({ on }: MachineProps) {
  return (
    <>
      <path
        d="M12.5 32.5C6.5 32.5 2.5 28.5 2.5 23.5c0-4.7 3.3-8.2 7.8-8.9C11.3 8.2 16.5 3.5 23 3.5c5.5 0 10 3.2 12 8 5.7-.1 10.5 4.3 10.5 10.3 0 6-4.5 10.7-10.5 10.7Z"
        fill={SKY.base}
      />
      <path
        d="M12.5 31.2c-5.3 0-8.7-3.4-8.7-7.7 0-.9.2-1.8.4-2.6 1.5 3.6 4.9 5.6 9.3 5.6h22c4 0 7-1.9 8.5-5.2.5 5.4-3.3 9.9-9 9.9Z"
        fill={SKY.shade}
        stroke="none"
      />
      <path d="M14 14.5c1-4 4.5-7 9-7" fill="none" stroke={SKY.light} strokeWidth="2.6" />
      <rect fill={METAL.base} height="18.5" rx="2.2" width="27" x="10.5" y="26" />
      <path d="M11 35.2h26" stroke={INK} strokeWidth="2" />
      {[30.7, 39.7].map(y => (
        <g key={y}>
          <circle cx="15.5" cy={y} fill={on ? LAMP : OFF.lamp} r="1.7" stroke="none" />
          <path d={`M21.5 ${y}H32.5`} stroke={SLATE.shade} strokeWidth="2.2" />
        </g>
      ))}
    </>
  );
}
