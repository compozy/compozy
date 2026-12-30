import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { sitePath } from "@/lib/site-locale";
import { ImageResponse } from "next/og";
import type { CSSProperties } from "react";
import { loadOGFonts } from "../fonts";
import { LogoLockup } from "../logo";
import {
  BEAM,
  BLOG_TITLE_SIZES,
  COLORS,
  FONTS,
  formatBlogDate,
  GLOW,
  OG_RESPONSE_HEADERS,
  SIZE,
  titleFontSize,
  truncate,
  truncatePath,
} from "../tokens";

export interface RenderBlogOGInput {
  locale?: Locale;
  title: string;
  description?: string;
  slug: string;
  date?: string;
  author?: string;
}

const canvasStyle: CSSProperties = {
  width: "100%",
  height: "100%",
  display: "flex",
  flexDirection: "column",
  justifyContent: "space-between",
  backgroundColor: COLORS.canvas,
  backgroundImage: GLOW,
  color: COLORS.textPrimary,
  fontFamily: FONTS.sans,
  padding: "72px",
};

const metaStyle: CSSProperties = {
  display: "flex",
  flexDirection: "row",
  alignItems: "center",
  gap: "20px",
  fontFamily: FONTS.mono,
  fontSize: "18px",
  letterSpacing: "0.06em",
  fontWeight: 500,
};

const titleStyle: CSSProperties = {
  fontFamily: FONTS.display,
  lineHeight: 1.02,
  letterSpacing: "-0.03em",
  color: COLORS.textPrimary,
  fontWeight: 400,
  maxWidth: "960px",
};

export async function renderBlogOG({
  locale = "en",
  title,
  description,
  slug,
  date,
  author,
}: RenderBlogOGInput): Promise<ImageResponse> {
  const fonts = await loadOGFonts();
  const safeTitle = truncate(title, 140);
  const safeDescription = truncate(description, 160);
  const formattedDate = formatBlogDate(date, locale);
  const trimmedSlug = slug.replace(/^posts\//, "");
  const headingFontSize = titleFontSize(safeTitle, BLOG_TITLE_SIZES);
  const footerUrl = truncatePath("compozy.com" + sitePath("/blog/" + trimmedSlug, locale), 64);

  return new ImageResponse(
    <div style={canvasStyle}>
      <div
        style={{
          display: "flex",
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
        }}
      >
        <LogoLockup height={48} letteringFill={COLORS.textPrimary} />
        <div style={metaStyle}>
          <span style={{ color: COLORS.brandText, textTransform: "uppercase" }}>
            {m.site_meta_og_blog({}, { locale })}
          </span>
          {formattedDate ? (
            <div style={{ display: "flex", alignItems: "center", gap: "20px" }}>
              <span
                style={{ width: "48px", height: "2px", borderRadius: "2px", backgroundImage: BEAM }}
              />
              <span style={{ color: COLORS.textSecondary }}>{formattedDate}</span>
            </div>
          ) : null}
        </div>
      </div>

      <div
        style={{
          display: "flex",
          flexDirection: "column",
          gap: "28px",
          maxWidth: "1056px",
        }}
      >
        <div style={{ ...titleStyle, fontSize: headingFontSize }}>{safeTitle}</div>
        {safeDescription ? (
          <div
            style={{
              fontFamily: FONTS.sans,
              fontSize: "22px",
              lineHeight: 1.5,
              color: COLORS.textSecondary,
              maxWidth: "880px",
              fontWeight: 400,
            }}
          >
            {safeDescription}
          </div>
        ) : null}
      </div>

      <div
        style={{
          display: "flex",
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
          borderTop: `1px solid ${COLORS.hairline}`,
          paddingTop: "24px",
        }}
      >
        <div
          style={{
            display: "flex",
            fontFamily: FONTS.mono,
            fontSize: "18px",
            color: COLORS.textSecondary,
            fontWeight: 500,
            letterSpacing: "0.04em",
          }}
        >
          {footerUrl}
        </div>
        {author ? (
          <div
            style={{
              display: "flex",
              fontFamily: FONTS.mono,
              fontSize: "16px",
              color: COLORS.textTertiary,
              fontWeight: 500,
              letterSpacing: "0.06em",
              textTransform: "uppercase",
            }}
          >
            {m.site_meta_og_byline({ author }, { locale })}
          </div>
        ) : null}
      </div>
    </div>,
    {
      ...SIZE,
      headers: OG_RESPONSE_HEADERS,
      fonts: fonts.map(font => ({
        name: font.name,
        data: font.data,
        weight: font.weight,
        style: font.style,
      })),
    }
  );
}
