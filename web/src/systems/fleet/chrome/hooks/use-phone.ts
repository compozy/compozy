import { useMediaQuery } from "@/hooks/use-media-query";

const PHONE = "(max-width: 639.98px)";

export function usePhone(): boolean {
  return useMediaQuery(PHONE);
}
