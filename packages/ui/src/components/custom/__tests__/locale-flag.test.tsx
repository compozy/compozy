// Invariant: LocaleFlag renders the matching country flag for every supported locale and
// exposes an accessible image role only when marked non-decorative.
import { localeNames, locales } from "@compozy/i18n";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { LocaleFlag } from "../locale-flag";

describe("LocaleFlag", () => {
  it("Should render a decorative flag for every supported locale by default", () => {
    for (const locale of locales) {
      const { container, unmount } = render(<LocaleFlag locale={locale} />);
      const flag = container.querySelector('[data-slot="locale-flag"]');
      expect(flag).toHaveAttribute("data-locale", locale);
      expect(flag).toHaveAttribute("aria-hidden", "true");
      expect(flag?.querySelector("svg")).not.toBeNull();
      unmount();
    }
  });

  it("Should expose an image role with the locale name when non-decorative", () => {
    render(<LocaleFlag locale="pt-BR" size="md" decorative={false} />);
    const img = screen.getByRole("img", { name: localeNames["pt-BR"] });
    expect(img).toHaveAttribute("data-locale", "pt-BR");
    expect(img).toHaveAttribute("data-size", "md");
  });

  it("Should keep clip-path ids unique when multiple Brazilian flags mount together", () => {
    const { container } = render(
      <>
        <LocaleFlag locale="pt-BR" />
        <LocaleFlag locale="pt-BR" />
      </>
    );
    const clipPaths = Array.from(container.querySelectorAll("clipPath"));
    expect(clipPaths).toHaveLength(2);
    expect(clipPaths[0]?.id).toBeTruthy();
    expect(clipPaths[0]?.id).not.toBe(clipPaths[1]?.id);
  });
});
