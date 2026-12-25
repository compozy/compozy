import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

const DESIGN_MD_BASE = "https://github.com/compozy/compozy/blob/main/DESIGN.md";

export function DesignSystemShowcaseLink() {
  const locale = useLocale();

  return (
    <Button
      nativeButton={false}
      size="sm"
      variant="outline"
      render={
        <a
          aria-label={m.design_showcase_open_design_md({}, { locale })}
          data-testid="showcase-open-design-md"
          href={DESIGN_MD_BASE}
          target="_blank"
          rel="noreferrer"
        />
      }
    >
      {m.design_showcase_open_design_md({}, { locale })}
    </Button>
  );
}
