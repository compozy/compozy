import { pageSchema } from "fumadocs-core/source/schema";
import { defineDocs } from "fumadocs-mdx/macro";
import { z } from "zod";
import { MATURITY_LEVELS } from "./doc-maturity";

// The page module carries both texts so revalidation can run without the authored MDX files.
export const docs = defineDocs({
  dir: "content/docs",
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
