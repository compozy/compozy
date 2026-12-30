export const SCHEMA_CONTEXT = "https://schema.org" as const;

export type JsonLdNode = Record<string, unknown>;

export interface JsonLdGraphDocument {
  "@context": typeof SCHEMA_CONTEXT;
  "@graph": readonly JsonLdNode[];
}

const JSON_LD_SCRIPT_ESCAPE_PATTERN = /[<>&\u2028\u2029]/g;

function escapeJsonLdScriptCharacter(character: string): string {
  switch (character) {
    case "<":
      return "\\u003c";
    case ">":
      return "\\u003e";
    case "&":
      return "\\u0026";
    case "\u2028":
      return "\\u2028";
    case "\u2029":
      return "\\u2029";
    default:
      return character;
  }
}

/** Escapes HTML/script-breaking characters and JS line separators inside a JSON-LD script body. */
export function serializeJsonLd(data: JsonLdNode | JsonLdGraphDocument): string {
  return JSON.stringify(data).replace(JSON_LD_SCRIPT_ESCAPE_PATTERN, escapeJsonLdScriptCharacter);
}

/** Wraps one or more non-null schema nodes in a single Schema.org `@graph` document. */
export function buildGraph(nodes: readonly (JsonLdNode | null | undefined)[]): JsonLdGraphDocument {
  const graph: JsonLdNode[] = [];
  for (const node of nodes) {
    if (node) graph.push(node);
  }
  return {
    "@context": SCHEMA_CONTEXT,
    "@graph": graph,
  };
}
