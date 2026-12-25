import type { Locale } from "@compozy/i18n";

/** What the conversion of one part reads from its message and from the reader. */
export interface ThreadPartContext {
  /** The part's position in the daemon's projected `message.parts`. */
  partIndex: number;
  /** The message's turn, for a part that names none. */
  turnId: string | undefined;
  /** When the daemon recorded the call of this tool part. */
  toolCalledAt: string | undefined;
  locale: Locale;
}

interface ConvertedPart<Converted> {
  context: ThreadPartContext;
  converted: Converted;
}

function sameContext(a: ThreadPartContext, b: ThreadPartContext): boolean {
  return (
    a.partIndex === b.partIndex &&
    a.turnId === b.turnId &&
    a.toolCalledAt === b.toolCalledAt &&
    a.locale === b.locale
  );
}

/**
 * Keeps the converted form of each source part. A live turn is one message that every stream frame
 * replaces, but the transcript keeps the identity of the parts that did not change. So a frame pays
 * only for the parts it changed, and an unchanged part keeps its identity in the thread.
 */
export function createThreadPartCache<Source extends object, Converted>(
  convert: (source: Source, context: ThreadPartContext) => Converted
): (source: Source, context: ThreadPartContext) => Converted {
  const convertedBySource = new WeakMap<Source, ConvertedPart<Converted>>();
  return (source, context) => {
    const known = convertedBySource.get(source);
    if (known && sameContext(known.context, context)) return known.converted;
    const converted = convert(source, context);
    convertedBySource.set(source, { context, converted });
    return converted;
  };
}
