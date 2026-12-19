import * as m from "@compozy/i18n/messages/computers";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

/** The name a computer scope shows: All computers, This computer, or the remote computer's name. */
export function computerScopeName(
  value: string,
  computers: readonly { id: string; name: string }[]
): string {
  if (value === "all") return m.computers_all_computers();
  if (value === LOCAL_COMPUTER_ID) return m.computers_this_computer();
  return computers.find(computer => computer.id === value)?.name ?? value;
}
