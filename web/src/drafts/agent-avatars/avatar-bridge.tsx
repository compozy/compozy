/**
 * The real components take only the looks of now. For an agent with a library character, this
 * bridge puts the character in the mark that the component draws. The dot, the needs-you mark and
 * the provider badge stay the ones of the component. In the product, `AgentAvatar` does this.
 */
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import type { AgentAvatarState } from "@compozy/client-core/identity";

import { MOOD_OF_STATE, type CharacterLook } from "../agent-avatars-shared/contract";
import { AgentHead } from "../agent-avatars-shared/library/agent-head";
import type { LooksByLabel } from "./cast";
import "./avatar-bridge.css";

interface Seat {
  host: HTMLElement;
  look: CharacterLook;
  state: AgentAvatarState;
  size: number;
}

const MARK = '[data-slot="agent-avatar"]';

/** The mark speaks "name, place, state". */
function lookFor(mark: HTMLElement, looks: LooksByLabel): CharacterLook | null {
  const name = mark.getAttribute("aria-label")?.split(", ")[0] ?? "";
  const look = looks[name];
  return look?.avatar === "character" ? look : null;
}

const drawnByLibrary = (mark: HTMLElement) =>
  mark.firstElementChild?.hasAttribute("data-mood") === true;

function hostIn(mark: HTMLElement, hosts: WeakMap<HTMLElement, HTMLElement>): HTMLElement {
  const old = hosts.get(mark);
  if (old?.parentElement === mark) return old;
  const host = document.createElement("span");
  host.dataset.slot = "avatar-bridge";
  mark.firstElementChild?.after(host);
  hosts.set(mark, host);
  return host;
}

function same(a: readonly Seat[], b: readonly Seat[]): boolean {
  return (
    a.length === b.length &&
    a.every((seat, at) => {
      const other = b[at]!;
      return (
        seat.host === other.host &&
        seat.look === other.look &&
        seat.state === other.state &&
        seat.size === other.size
      );
    })
  );
}

export function AvatarBridge({ looks, children }: { looks: LooksByLabel; children: ReactNode }) {
  const [seats, setSeats] = useState<readonly Seat[]>([]);
  const hosts = useRef(new WeakMap<HTMLElement, HTMLElement>());

  useLayoutEffect(() => {
    const scan = () => {
      const next: Seat[] = [];
      for (const mark of document.querySelectorAll<HTMLElement>(MARK)) {
        const look = drawnByLibrary(mark) ? null : lookFor(mark, looks);
        if (!look) {
          hosts.current.get(mark)?.remove();
          hosts.current.delete(mark);
          continue;
        }
        next.push({
          host: hostIn(mark, hosts.current),
          look,
          state: (mark.dataset.state ?? "unknown") as AgentAvatarState,
          size: Number.parseFloat(mark.style.width) || mark.offsetWidth,
        });
      }
      setSeats(old => (same(old, next) ? old : next));
    };
    scan();
    // Dialogs, hover cards and menus open in portals, so the whole document is in view.
    const observer = new MutationObserver(scan);
    observer.observe(document.body, {
      attributeFilter: ["aria-label", "data-state"],
      attributes: true,
      childList: true,
      subtree: true,
    });
    return () => observer.disconnect();
  }, [looks]);

  return (
    <>
      {children}
      {seats.map(({ host, look, state, size }, at) =>
        // A seat is its place in the document.
        // oxlint-disable-next-line react/no-array-index-key
        createPortal(<AgentHead look={look} mood={MOOD_OF_STATE[state]} size={size} />, host, at)
      )}
    </>
  );
}
