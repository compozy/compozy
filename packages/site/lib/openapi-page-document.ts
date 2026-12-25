import type { OpenAPIPageProps_Preloaded } from "fumadocs-openapi/ui";

const SCHEMA_REF = "#/components/schemas/";

/** Every schema that `root` reaches through references, directly or through another schema. */
function reachedSchemas(root: unknown, schemas: Record<string, unknown>): Set<string> {
  const reached = new Set<string>();
  const queue = [root];
  while (queue.length > 0) {
    const node = queue.pop();
    if (typeof node === "string") {
      if (!node.startsWith(SCHEMA_REF)) continue;
      const name = node.slice(SCHEMA_REF.length).split("/")[0] ?? "";
      if (!(name in schemas) || reached.has(name)) continue;
      reached.add(name);
      queue.push(schemas[name]);
    } else if (typeof node === "object" && node !== null) {
      queue.push(...Object.values(node));
    }
  }
  return reached;
}

/**
 * Keep only the part of the contract that one API page renders: the paths of its operations and
 * the schemas they reach.
 *
 * The page is a client component, so its document travels in the HTML and again in each prefetch
 * of the page. The full contract is 2 MB, and most pages need less than 50 KB of it.
 */
export function withPageDocument(props: OpenAPIPageProps_Preloaded): OpenAPIPageProps_Preloaded {
  const document = props.preloaded.docs[props.document];
  if (!document) return props;

  const paths = Object.fromEntries(
    (props.operations ?? []).flatMap(({ path }) => {
      const item = document.paths?.[path];
      return item ? [[path, item]] : [];
    })
  );
  const { schemas = {}, ...components } = document.components ?? {};
  const reached = reachedSchemas([paths, document.webhooks, components], schemas);
  return {
    ...props,
    preloaded: {
      ...props.preloaded,
      docs: {
        [props.document]: {
          ...document,
          paths,
          components: {
            ...components,
            schemas: Object.fromEntries(
              Object.entries(schemas).filter(([name]) => reached.has(name))
            ),
          },
        },
      },
    },
  };
}
