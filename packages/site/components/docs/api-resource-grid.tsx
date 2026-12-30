/** Categorized SSR grid of every generated API reference resource page for `/docs/api/`. */
import type { Locale } from "@compozy/i18n";
import { cn } from "@compozy/ui";
import Link from "@/components/site/site-link";

import { FOCUS } from "@/components/docs/docs-classes";
import { formatApiEndpointCount } from "@/lib/api-reference-markdown";
import { apiResourceGroups } from "@/lib/api-resource-groups";

export function ApiResourceGrid({ locale = "en" }: { locale?: Locale } = {}) {
  const groups = apiResourceGroups(locale);
  if (groups.length === 0) return null;
  return (
    <div className="not-prose mt-8 flex flex-col gap-10">
      {groups.map(group => (
        <section key={group.id} aria-label={group.heading}>
          <h3 className="m-0 mb-3 font-display text-[20px]/[1.25] font-normal tracking-[-0.02em] text-fg">
            {group.heading}
          </h3>
          <ul className="m-0 grid list-none gap-3 p-0 sm:grid-cols-2 lg:grid-cols-3">
            {group.items.map(item => {
              const count = item.endpoints.toLocaleString(locale);
              const summary = formatApiEndpointCount(item.endpoints, locale);
              return (
                <li key={item.slug}>
                  <Link
                    href={item.url}
                    className={cn(
                      "group flex w-full flex-col gap-2 rounded-[14px] border border-site-light-090 bg-site-light-025 p-4 text-left transition-colors hover:border-site-light-200 hover:bg-site-light-040",
                      FOCUS
                    )}
                  >
                    <span className="flex items-baseline justify-between gap-3 text-[15.5px] text-fg">
                      {item.title}
                      <span className="font-mono text-[12px] text-subtle tabular-nums">
                        {count}
                      </span>
                    </span>
                    <span className="font-mono text-[12px] text-muted-foreground">{summary}</span>
                  </Link>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
    </div>
  );
}
