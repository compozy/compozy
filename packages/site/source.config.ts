import { COMPOZY_CODE_THEMES } from "@compozy/ui/lib/code-theme";
import { remarkTranslatedHeadings } from "./lib/translated-headings";
import { defineConfig } from "fumadocs-mdx/config";

/**
 * Keeps the authored MDX body (frontmatter blanked out by the loader) on `file.data.rawSource`, for
 * `postprocess.valueToExport` to compile into the page module.
 */
function remarkRawSource() {
  return (_tree: unknown, file: { value: unknown; data: Record<string, unknown> }) => {
    file.data.rawSource = String(file.value).replace(/^\n+/, "");
  };
}

export default defineConfig({
  mdxOptions: {
    remarkPlugins: defaults => [remarkTranslatedHeadings, remarkRawSource, ...defaults],
    rehypeCodeOptions: {
      // The docs code frame labels each block by language and turns one-line shell commands into
      // a prompt line; the class on `code` is how the `pre` renderer learns the language.
      addLanguageClass: true,
      themes: {
        light: COMPOZY_CODE_THEMES.light,
        dark: COMPOZY_CODE_THEMES.dark,
      },
    },
  },
});
