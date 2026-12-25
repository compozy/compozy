/**
 * The text of a release, rendered on the server. The look is that of the app's `Markdown`, which
 * reads text that still arrives: here the text is complete, so the browser needs no parser.
 */
import { cn } from "@compozy/ui";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

import { ScrollRegion } from "@/components/docs/scroll-region";

const PROSE = cn(
  // The app's 13.5px body token (the site's own `--text-body` is smaller).
  "min-w-0 text-[13.5px] leading-prose wrap-anywhere text-fg",
  "[&_p]:my-3.5 [&_li>p]:my-1.5 [&_strong]:font-semibold [&_strong]:text-fg-strong",
  "[&_:is(ol,ul)]:my-3.5 [&_:is(ol,ul)]:pl-6 [&_ol]:list-decimal [&_ul]:list-disc [&_ul_ul]:list-[circle]",
  "[&_li]:my-1.5 [&_li]:pl-0.5 [&_li]:marker:text-muted-foreground",
  "[&_:is(ol,ul)>li:first-child]:mt-0 [&_:is(ol,ul)>li:last-child]:mb-0",
  "[&_p:has(+:is(ol,ul))]:mb-2 [&_p+:is(ol,ul)]:mt-0 [&_li>:is(ol,ul)]:mt-1.5 [&_li>:is(ol,ul)]:mb-2",
  "[&_a]:text-fg-2 [&_a]:underline [&_a]:decoration-1 [&_a]:underline-offset-[3px] [&_a:hover]:decoration-2",
  "[&_a]:rounded-xs [&_a]:outline-none [&_a:focus-visible]:shadow-focus-ring",
  "[&_blockquote]:my-5 [&_blockquote]:border-l-2 [&_blockquote]:border-line-focus [&_blockquote]:pl-4 [&_blockquote]:text-muted-foreground",
  "[&_:is(h3,h4,h5,h6)]:mt-6 [&_:is(h3,h4,h5,h6)]:mb-1.5 [&_:is(h3,h4,h5,h6)]:text-card-title [&_:is(h3,h4,h5,h6)]:font-semibold [&_:is(h3,h4,h5,h6)]:text-fg-strong",
  "[&_:not(pre)>code]:rounded-xs [&_:not(pre)>code]:bg-code-bg [&_:not(pre)>code]:px-0.5 [&_:not(pre)>code]:py-px [&_:not(pre)>code]:font-mono [&_:not(pre)>code]:text-inline-code",
  "[&_:is(th,td)]:border-b [&_:is(th,td)]:border-line [&_:is(th,td)]:px-3 [&_:is(th,td)]:py-2 [&_:is(th,td)]:align-top [&_tr:last-child>td]:border-b-0",
  "[&_td]:[overflow-wrap:normal] [&_th]:text-left [&_th]:font-medium [&_th]:whitespace-nowrap [&_th]:text-muted-foreground",
  "[&>:first-child]:mt-0 [&>:last-child]:mb-0"
);

const REMARK_PLUGINS = [remarkGfm];

const COMPONENTS: Components = {
  pre: ({ children }) => (
    <ScrollRegion
      as="pre"
      content="code"
      className="my-3 rounded-lg bg-code-bg p-3 font-mono text-form-input"
    >
      {children}
    </ScrollRegion>
  ),
  table: ({ children }) => (
    <ScrollRegion content="table" className="my-5 rounded-sm border border-line-strong">
      <table className="w-full border-collapse tabular-nums">{children}</table>
    </ScrollRegion>
  ),
  // The security policy blocks images from other hosts, so an image in a release shows as its text.
  img: ({ alt }) => <em>{alt}</em>,
};

export function ReleaseMarkdown({ children }: { children: string }) {
  return (
    <div className={PROSE}>
      <ReactMarkdown skipHtml remarkPlugins={REMARK_PLUGINS} components={COMPONENTS}>
        {children}
      </ReactMarkdown>
    </div>
  );
}
