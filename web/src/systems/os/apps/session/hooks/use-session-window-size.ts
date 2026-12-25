import { useState } from "react";

import { useMeasuredWidth } from "@/hooks/use-measured-width";
import { isSessionWindowPhone } from "@/systems/session";

/** The board and empty list use the width of their own window. */
export function useSessionWindowSize() {
  const [body, setBody] = useState<HTMLDivElement | null>(null);
  const width = useMeasuredWidth(body);
  return { setBody, width, phone: isSessionWindowPhone(width) };
}
