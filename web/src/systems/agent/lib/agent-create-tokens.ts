/** The token lists of the create draft: tools, toolsets, denied tools and disabled skills. */

export function appendAgentCreateTokens(current: readonly string[], rawInput: string): string[] {
  const next = [...current];
  const seen = new Set(next);
  for (const token of splitAgentCreateTokens(rawInput)) {
    if (seen.has(token)) continue;
    seen.add(token);
    next.push(token);
  }
  return next;
}

export function removeAgentCreateToken(current: readonly string[], target: string): string[] {
  return current.filter(value => value !== target);
}

export function splitAgentCreateTokens(rawInput: string): string[] {
  const values = rawInput.split(/[,\n]/).flatMap(value => {
    const token = value.trim();
    return token ? [token] : [];
  });
  return [...new Set(values)];
}

export function sameTokenList(left: readonly string[], right: readonly string[]): boolean {
  if (left.length !== right.length) return false;
  return left.every((value, index) => value === right[index]);
}

export function normalizeOrderedTokens(values: readonly string[]): string[] {
  const seen = new Set<string>();
  const normalized: string[] = [];
  for (const value of values) {
    const trimmed = value.trim();
    if (trimmed.length === 0 || seen.has(trimmed)) continue;
    seen.add(trimmed);
    normalized.push(trimmed);
  }
  return normalized;
}
