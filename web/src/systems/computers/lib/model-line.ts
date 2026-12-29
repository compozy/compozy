const plain = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ");

/**
 * The model, unless it is unknown or the name already says it: "mac-mini-02" is a Mac mini for
 * everyone.
 */
export function modelLine({ name, model }: { name: string; model?: string }): string | null {
  if (!model || plain(name).includes(plain(model))) return null;
  return model;
}
