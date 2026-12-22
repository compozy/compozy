import type { ReactNode } from "react";

/**
 * The object of a tool line, with where it is when the name alone does not say it. A page is the
 * subject of its line, so its name takes the full ink. The host keeps the quiet one,
 * and leaves a collapsed line that is too narrow to show both.
 */
export function SessionToolCallPreview({
  title,
  detail,
  page,
  children,
}: {
  title?: string;
  detail: string | null;
  page: boolean;
  children: ReactNode;
}) {
  if (page)
    return (
      <span
        title={title}
        className="flex min-w-0 items-baseline gap-1.5 group-data-[expanded=true]/tool-row:block"
      >
        <span className="min-w-0 truncate font-medium text-fg group-data-[expanded=true]/tool-row:whitespace-normal">
          {children}
        </span>{" "}
        {detail ? (
          <span className="min-w-14 shrink-[3] truncate text-transcript-meta text-muted-foreground @max-xs/browser-step:group-data-[expanded=false]/tool-row:hidden">
            {detail}
          </span>
        ) : null}
      </span>
    );
  return (
    <span title={title}>
      {children}
      {detail ? (
        <>
          {" "}
          <span className="text-transcript-meta text-muted-foreground">{detail}</span>
        </>
      ) : null}
    </span>
  );
}
