import * as m from "@compozy/i18n/messages/site_changelog";
import type { Locale } from "@compozy/i18n";
/** The honest fallback when GitHub release data cannot be loaded. */
import { Empty, cn } from "@compozy/ui";
import { CloudOff } from "@compozy/ui/icons";

import { CONTAINER } from "@/components/site/layout";
import { H1, Muted } from "@/components/site/primitives";
import { COMPOZY_REPOSITORY } from "@/lib/changelog/types";

export function ChangelogUnavailable({ locale }: { locale: Locale }) {
  return (
    <div className={cn(CONTAINER, "pt-32 pb-28 md:pt-40")}>
      <div className="[&_h1]:md:text-[80px]">
        <H1>{m.site_changelog_title({}, { locale })}</H1>
      </div>
      <div className="mt-12">
        <Empty
          framed
          icon={<CloudOff />}
          title={m.site_changelog_load_failed({}, { locale })}
          description={m.site_changelog_reason({}, { locale })}
        />
      </div>
      <Muted className="mt-6">
        {m.site_changelog_read({}, { locale })}{" "}
        <a
          href={`${COMPOZY_REPOSITORY.url}/releases`}
          className="text-fg underline underline-offset-4"
        >
          GitHub Releases
        </a>
        .
      </Muted>
    </div>
  );
}
