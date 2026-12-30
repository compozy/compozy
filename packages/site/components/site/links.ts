/** Absolute http(s) URLs leave the site in a new tab; everything else is a client-side route. */
export function isExternalHref(href: string) {
  return /^https?:\/\//.test(href);
}

/** Non-HTML public feeds and plain-text discovery documents bypass client-side RSC prefetching. */
export function isDocumentHref(href: string) {
  return /\.(?:xml|txt|md)$/i.test(href);
}
