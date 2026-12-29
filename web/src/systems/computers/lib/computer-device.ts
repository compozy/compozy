/** The machines that have a drawing. The daemon reports one of them as `device_kind`. */
export const COMPUTER_DEVICES = [
  "macbook",
  "mac-studio",
  "mac-mini",
  "imac",
  "pc-laptop",
  "pc-tower",
  "server",
  "cloud",
] as const;

export type ComputerDevice = (typeof COMPUTER_DEVICES)[number];

/** Null for an older daemon that reports nothing, and for a kind that this app does not know. */
export function normalizeComputerDevice(kind?: string | null): ComputerDevice | null {
  return COMPUTER_DEVICES.find(device => device === kind) ?? null;
}
