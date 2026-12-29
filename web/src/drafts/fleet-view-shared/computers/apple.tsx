/** Four Mac shapes. They have no mark of a brand: the body alone names the machine. */
import type { MachineProps } from "./machine";
import { INK, LAMP, METAL, OFF, ROSE, SCREEN } from "./palette";

export function MacBook({ on }: MachineProps) {
  return (
    <>
      <rect fill={METAL.shade} height="27.5" rx="4" width="37" x="5.5" y="5" />
      <rect fill={INK} height="24.5" rx="2.4" stroke="none" width="33.4" x="7.3" y="7" />
      <rect
        fill={on ? SCREEN.violet : OFF.screen}
        height="19.5"
        rx="1.2"
        stroke="none"
        width="30"
        x="9"
        y="10"
      />
      {on ? (
        <g stroke="none">
          <path
            d="M9 24.5C15 17 21 27 27.5 20.5S36 13 39 14.5V28.3a1.2 1.2 0 0 1-1.2 1.2H10.2A1.2 1.2 0 0 1 9 28.3Z"
            fill={SCREEN.orchid}
          />
          <path
            d="M14 29.5c5-6 10-1 14.5-4.5S36 20 39 21.5v6.8a1.2 1.2 0 0 1-1.2 1.2Z"
            fill={SCREEN.peach}
          />
        </g>
      ) : null}
      <path
        d="M20.5 9.5h7v2a1.5 1.5 0 0 1-1.5 1.5h-4a1.5 1.5 0 0 1-1.5-1.5Z"
        fill={INK}
        stroke="none"
      />
      <path d="M2.5 33.5h43v1.3c0 3-2 4.9-5 4.9h-33c-3 0-5-1.9-5-4.9Z" fill={METAL.base} />
      <path
        d="M4.3 36.6h39.4c-.6 1.2-1.8 1.9-3.3 1.9H7.6c-1.5 0-2.7-.7-3.3-1.9Z"
        fill={METAL.shade}
        stroke="none"
      />
      <path
        d="M18.5 33.7h11c0 1.5-1 2.3-2.4 2.3h-6.2c-1.4 0-2.4-.8-2.4-2.3Z"
        fill={METAL.deep}
        stroke="none"
      />
    </>
  );
}

export function MacStudio({ on }: MachineProps) {
  return (
    <>
      <path
        d="M4 17.5C4 11.5 8 8.5 13 8.5h22c5 0 9 3 9 9V35.5a5 5 0 0 1-5 5H9a5 5 0 0 1-5-5Z"
        fill={METAL.base}
      />
      <path
        d="M5.3 18.2C5.3 12.7 8.6 9.8 13 9.8h22c4.4 0 7.7 2.9 7.7 8.4-1.4-1.5-3.3-2.2-5.7-2.2H11c-2.4 0-4.3.7-5.7 2.2Z"
        fill={METAL.light}
        stroke="none"
      />
      <path
        d="M5.3 34.3h37.4v1.2a3.7 3.7 0 0 1-3.7 3.7H9a3.7 3.7 0 0 1-3.7-3.7Z"
        fill={METAL.shade}
        stroke="none"
      />
      <g strokeWidth="3.4">
        <path d="M11.5 24.5v4M17.5 24.5v4M26.5 28.5h8.5" />
      </g>
      <circle cx="37.5" cy="23.5" fill={on ? LAMP : OFF.lamp} r="1.9" stroke="none" />
    </>
  );
}

export function MacMini({ on }: MachineProps) {
  return (
    <>
      <path
        d="M8.3 16.8c.9-2.5 2.7-3.8 5.4-3.8h20.6c2.7 0 4.5 1.3 5.4 3.8l4.5 10.7c.2.5.3 1 .3 1.5v4a4.5 4.5 0 0 1-4.5 4.5H8a4.5 4.5 0 0 1-4.5-4.5v-4c0-.5.1-1 .3-1.5Z"
        fill={METAL.base}
      />
      <path
        d="M9.5 17.4c.7-2 2-3.1 4.2-3.1h20.6c2.2 0 3.5 1.1 4.2 3.1l3.8 9.1c-.7-.3-1.5-.5-2.3-.5H8c-.8 0-1.6.2-2.3.5Z"
        fill={METAL.light}
        stroke="none"
      />
      <g strokeWidth="3.2">
        <path d="M11 32h4.5M20.5 32H25" />
      </g>
      <circle cx="36.5" cy="32" fill={on ? LAMP : OFF.lamp} r="1.9" stroke="none" />
    </>
  );
}

export function IMac({ on }: MachineProps) {
  return (
    <>
      <path d="M18.5 34h11l1.5 8h-14Z" fill={ROSE.shade} />
      <rect fill={ROSE.light} height="4.6" rx="2" width="22" x="13" y="40" />
      <rect fill={ROSE.base} height="31" rx="3.4" width="42" x="3" y="4" />
      <path
        d="M6.4 5.3h35.2a2.1 2.1 0 0 1 2.1 2.1v19.8H4.3V7.4a2.1 2.1 0 0 1 2.1-2.1Z"
        fill={METAL.light}
        stroke="none"
      />
      <rect
        fill={on ? SCREEN.sea : OFF.screen}
        height="18.3"
        rx=".8"
        stroke="none"
        width="34.6"
        x="6.7"
        y="7.7"
      />
      {on ? (
        <g stroke="none">
          <path d="M6.7 19c6-6 11 2 17.5-2.5S35 9 41.3 12.5V26H6.7Z" fill={SCREEN.leaf} />
          <path d="M6.7 23.5c8-4.5 13 .5 19-2.2s9.6-5.3 15.6-3V26H6.7Z" fill="#f4e3a1" />
        </g>
      ) : null}
      <path d="M4 27.7h40" strokeWidth="1.6" />
    </>
  );
}
