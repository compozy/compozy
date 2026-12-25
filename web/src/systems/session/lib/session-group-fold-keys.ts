import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

/** Qualifies a fold key with its lens and, for remote computers, the owning computer id. */
export function qualifySessionGroupFoldKey(
  foldLens: string,
  key: string,
  computerId?: ComputerId
): string {
  const normalizedComputer = normalizeComputerId(computerId);
  if (!isRemoteComputerId(normalizedComputer)) return `${foldLens}\u0000${key}`;
  if (
    key.startsWith(`project:${normalizedComputer}:`) ||
    key.startsWith(`profile:${normalizedComputer}:`) ||
    key.startsWith("computer:")
  ) {
    return `${foldLens}\u0000${key}`;
  }
  if (key.startsWith("project:")) {
    return `${foldLens}\u0000project:${normalizedComputer}:${key.slice("project:".length)}`;
  }
  if (key.startsWith("profile:")) {
    return `${foldLens}\u0000profile:${normalizedComputer}:${key.slice("profile:".length)}`;
  }
  return `${foldLens}\u0000project:${normalizedComputer}:${key}`;
}
