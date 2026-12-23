import type { Meta, StoryObj } from "@storybook/react-vite";
import * as React from "react";

import { TerminalView, type TerminalViewHandle } from "../terminal/terminal-view";

/**
 * The stories drive the real emulator: the engine loader is left at its default
 * so what renders here is what renders in the app, byte for byte.
 */
const meta: Meta<typeof TerminalView> = {
  title: "components/ui/TerminalView",
  component: TerminalView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Live byte-stream grid. Bytes arrive through the imperative handle, the size it can host is proposed but never self-applied, and read-only suppresses local input without claiming authority over who may write.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Written out rather than pasted raw, so the sequences stay readable in source. */
const ESC = "\u001b";

function sgr(code: string, text: string): string {
  return `${ESC}[${code}m${text}${ESC}[0m`;
}

const SESSION_TRANSCRIPT = [
  `${sgr("32", "$")} bun run dev\r\n`,
  `${sgr("1;32", "  VITE v6.0.3")}  ready in ${sgr("1", "412 ms")}\r\n\r\n`,
  `  ${sgr("32", "➜")}  ${sgr("1", "Local:")}   ${sgr("36", "http://localhost:5173/")}\r\n`,
  `  ${sgr("32", "➜")}  ${sgr("1", "Network:")} ${sgr("36", "http://192.168.0.14:5173/")}\r\n\r\n`,
  `${sgr("90", "12:41:03")} ${sgr("36", "[vite]")} hmr update ${sgr("34", "/src/systems/terminal/terminal-pane.tsx")}\r\n`,
  `${sgr("90", "12:41:09")} ${sgr("36", "[vite]")} page reload ${sgr("34", "src/routes/_app/terminal/index.tsx")}\r\n`,
  `${sgr("32", "$")} `,
].join("");

const PALETTE_PROBE = buildPaletteProbe();
const BOX_DRAWING_PROBE = buildBoxDrawingProbe();
const FULL_SCREEN_PROBE = buildFullScreenProbe();
const SCROLLBACK_PROBE = Array.from(
  { length: 240 },
  (_unused, index) =>
    `${sgr("90", String(index + 1).padStart(4, " "))} GET /api/terminals ${sgr("32", "200")} ${(index % 9) + 1}ms\r\n`
).join("");

/** Writes a fixture transcript once the emulator is attached. */
function useSeededTerminal(payload: string) {
  const handleRef = React.useRef<TerminalViewHandle>(null);
  React.useEffect(() => {
    let cancelled = false;
    const timer = setTimeout(() => {
      if (!cancelled) void handleRef.current?.write(payload);
    }, 0);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [payload]);
  return handleRef;
}

function TerminalStage({
  instanceId,
  payload,
  readOnly,
  label,
  isHostShortcut,
}: {
  instanceId: string;
  payload: string;
  readOnly?: boolean;
  label: string;
  isHostShortcut?: (event: KeyboardEvent) => boolean;
}) {
  const handleRef = useSeededTerminal(payload);
  return (
    <div className="flex h-[420px] w-full flex-col bg-terminal-bg font-mono text-terminal tracking-mono">
      <TerminalView
        aria-label={label}
        handleRef={handleRef}
        instanceId={instanceId}
        isHostShortcut={isHostShortcut}
        readOnly={readOnly}
      />
    </div>
  );
}

export const Writable: Story = {
  name: "Writable — solid cursor",
  render: () => (
    <TerminalStage
      instanceId="story-terminal-writable"
      label="Terminal output"
      payload={SESSION_TRANSCRIPT}
    />
  ),
};

export const ReadOnly: Story = {
  name: "Read-only — hollow cursor",
  render: () => (
    <TerminalStage
      instanceId="story-terminal-readonly"
      label="Terminal output — watching"
      payload={SESSION_TRANSCRIPT}
      readOnly
    />
  ),
};

/** Option+H/J/K/L belong to the host here; every other chord reaches the shell. */
function bindsOptionHjkl(event: KeyboardEvent): boolean {
  return (
    event.altKey &&
    !event.metaKey &&
    !event.ctrlKey &&
    ["KeyH", "KeyJ", "KeyK", "KeyL"].includes(event.code)
  );
}

export const HostShortcuts: Story = {
  name: "Host shortcuts — bound chords leave the shell",
  parameters: {
    docs: {
      description: {
        story:
          "`isHostShortcut` names the chords the host runs from the terminal. A bound chord is released to the page instead of typed (Option+H/J/K/L here); unbound chords, Ctrl chords on macOS among them, still reach the shell.",
      },
    },
  },
  render: () => (
    <TerminalStage
      instanceId="story-terminal-host-shortcuts"
      isHostShortcut={bindsOptionHjkl}
      label="Terminal output"
      payload={SESSION_TRANSCRIPT}
    />
  ),
};

export const AnsiRamp: Story = {
  name: "ANSI ramp",
  parameters: {
    docs: {
      description: {
        story:
          "Every index of the ramp, painted by the emulator from the `--terminal-ansi-*` tokens. Indices 1, 2 and 3 ride the danger, success and warning lanes; index 8 is dim by terminal convention and is never a legal colour for UI copy.",
      },
    },
  },
  render: () => (
    <TerminalStage
      instanceId="story-terminal-ansi"
      label="ANSI colour ramp"
      payload={PALETTE_PROBE}
      readOnly
    />
  ),
};

export const BoxDrawing: Story = {
  name: "Box drawing — lines join between rows",
  parameters: {
    docs: {
      description: {
        story:
          "A row is as tall as the CSS line height, not that height times the face's own spacing, so vertical strokes meet with either renderer.",
      },
    },
  },
  render: () => (
    <TerminalStage
      instanceId="story-terminal-box-drawing"
      label="Box drawing"
      payload={BOX_DRAWING_PROBE}
      readOnly
    />
  ),
};

export const AlternateScreen: Story = {
  name: "Alternate screen — no padding",
  render: () => (
    <TerminalStage
      instanceId="story-terminal-alternate"
      label="Full-screen program"
      payload={FULL_SCREEN_PROBE}
    />
  ),
};

export const Scrollback: Story = {
  name: "Scrollback — the bar shows while scrolling",
  render: () => (
    <TerminalStage
      instanceId="story-terminal-scrollback"
      label="Request log"
      payload={SCROLLBACK_PROBE}
    />
  ),
};

function buildBoxDrawingProbe(): string {
  return [
    "┌──────────────┬──────────┬────────┐\r\n",
    `│ ${sgr("1", "package")}      │ ${sgr("1", "tests")}    │ ${sgr("1", "time")}   │\r\n`,
    "├──────────────┼──────────┼────────┤\r\n",
    `│ @compozy/ui  │ ${sgr("32", "412 pass")} │ 3.1s   │\r\n`,
    `│ web          │ ${sgr("32", "2.9k ok")}  │ 21.4s  │\r\n`,
    `│ daemon       │ ${sgr("31", "1 fail")}   │ 48.0s  │\r\n`,
    "└──────────────┴──────────┴────────┘\r\n\r\n",
    `${sgr("36", "▁▂▃▄▅▆▇█")} ${sgr("32", "████████░░░░")} 66%\r\n`,
  ].join("");
}

/** A process monitor that fills the screen edge to edge. */
function buildFullScreenProbe(): string {
  const bar = (label: string, used: number, color: string) =>
    `${sgr("36", label)}[${sgr(color, "|".repeat(used))}${" ".repeat(24 - used)}]\r\n`;
  const rows = [
    ["4121", "node", "61.2", "vite --port 5173"],
    ["4188", "go", "24.8", "go test ./internal/terminal"],
    ["3902", "compozy", "3.4", "compozy daemon"],
    ["611", "zsh", "0.1", "-zsh"],
  ];
  return [
    `${ESC}[?1049h${ESC}[2J${ESC}[H`,
    bar("  1", 18, "32"),
    bar("  2", 9, "32"),
    bar("Mem", 14, "33"),
    "\r\n",
    `${ESC}[30;42m${"  PID COMMAND   CPU%  ARGUMENTS"}${ESC}[K${ESC}[0m\r\n`,
    ...rows.map(
      ([pid, command, cpu, line], index) =>
        `${index === 0 ? `${ESC}[30;46m` : ""}${pid.padStart(5)} ${command.padEnd(9)} ${cpu.padStart(4)}  ${line}${ESC}[K${ESC}[0m\r\n`
    ),
  ].join("");
}

function buildPaletteProbe(): string {
  const standard = Array.from({ length: 8 }, (_unused, index) =>
    sgr(`3${index}`, ` ${String(index).padStart(2, " ")} `)
  ).join("");
  const bright = Array.from({ length: 8 }, (_unused, index) =>
    sgr(`9${index}`, ` ${String(index + 8).padStart(2, " ")} `)
  ).join("");
  return [
    "ANSI 0-7\r\n",
    `${standard}\r\n\r\n`,
    "ANSI 8-15\r\n",
    `${bright}\r\n\r\n`,
    `${sgr("31", "fail")}  ${sgr("32", "pass")}  ${sgr("33", "approx")}  ${sgr("90", "dim")}\r\n`,
  ].join("");
}
