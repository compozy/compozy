import { useMediaQuery } from "../../../always-on-agents-shared/hooks/use-media-query";

const PHONE = "(max-width: 639.98px)";

export function usePhone(): boolean {
  return useMediaQuery(PHONE);
}
