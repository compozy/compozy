import { useState } from "react";
import type { StartLink, StartProps } from "../components/browser-start-page";

export function addressLinkKey(link: StartLink) {
  return link.owner ? JSON.stringify([link.owner, link.url]) : link.url;
}

// A typed URL moves ahead of matching tabs. Track the mounted option because
// cmdk can retain the previous option ID when the first result changes.
export function useAddressSelection({ tabs, servers, recent }: StartProps, direct: boolean) {
  const [selected, setValue] = useState("");
  const first = tabs[0]
    ? "tab:" + tabs[0].id
    : servers[0]
      ? addressLinkKey(servers[0])
      : recent[0]?.url;
  const value = selected || (direct ? "address" : (first ?? "address"));
  const [activeId, setActiveId] = useState<string>();
  function activeOption(node: HTMLDivElement | null) {
    if (node) setActiveId(node.id);
  }
  function option(candidate: string) {
    return { value: candidate, ref: candidate === value ? activeOption : undefined };
  }
  return { value, setValue, activeId, option };
}
