import { useMediaQuery } from "@/hooks/use-media-query";

/** The map shows one computer at a time below this width. */
const PHONE = "(max-width: 639.98px)";

export function usePhone(): boolean {
  return useMediaQuery(PHONE);
}
