import { pageSchema } from "fumadocs-core/source/schema";
import { defineDocs } from "fumadocs-mdx/macro";
import { z } from "zod";
import { MATURITY_LEVELS } from "./doc-maturity";

// Maturity is a runtime claim and belongs in frontmatter. The masthead renders it once, and
// COPY.md's claim standards apply to a fixed vocabulary. Pages about shipped behavior omit it.
export const docs = defineDocs({
  dir: "content/docs",
  docs: {
    async: false,
    schema: pageSchema.extend({
      maturity: z.enum(MATURITY_LEVELS).optional(),
    }),
    // Each page module carries its own text because the revalidation function has no access to
    // `content/docs` files. The CLI, API, and SDK templates parse the authored `rawSource` body.
    // The llms routes use processed Markdown with includes inlined and imports and exports removed.
    postprocess: {
      includeProcessedMarkdown: { headingIds: false },
      valueToExport: ["rawSource"],
    },
  },
});

// The macro requires literal collection roots. Keep postprocessing identical for both trees.
export const portugueseDocs = defineDocs({
  dir: "content/docs-pt-BR",
  docs: {
    async: false,
    schema: pageSchema.extend({
      maturity: z.enum(MATURITY_LEVELS).optional(),
    }),
    postprocess: {
      includeProcessedMarkdown: { headingIds: false },
      valueToExport: ["rawSource"],
    },
  },
});
