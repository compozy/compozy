export const INVALID_TERMINAL_SHELL = "invalid_terminal_shell";

export function validateTerminalShell(value: string): typeof INVALID_TERMINAL_SHELL | null {
  if (value === "") return null;
  const trimmed = value.trim();
  const containsSeparator = value.includes("/") || value.includes("\\");
  const absolute =
    value.startsWith("/") || /^[A-Za-z]:[\\/]/.test(value) || value.startsWith("\\\\");
  if (trimmed !== value || value.includes("\0") || (containsSeparator && !absolute)) {
    return INVALID_TERMINAL_SHELL;
  }
  return null;
}
