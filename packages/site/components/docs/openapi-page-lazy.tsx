"use client";

import dynamic from "next/dynamic";

/**
 * The API reference in its own bundle. All docs pages share one route, so a direct import puts the
 * reference and its Markdown parser (about 110 KB compressed) on every one of them. The server
 * still renders the page. Without a `loading` option Next.js adds no Suspense boundary, so the
 * HTML keeps the content in place.
 */
export const OpenAPIPage = dynamic(() =>
  import("@/components/docs/openapi-page").then(page => page.OpenAPIPage)
);
