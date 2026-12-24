/** Text with the matched words marked, and who wrote it. */
import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

import type { SearchAuthor, SearchSegment } from "./types";

/** A row marks words with weight and ink, not with a plate. */
export function SearchSegments({ segments }: { segments: readonly SearchSegment[] }) {
  return (
    <>
      {segments.map((segment, index) =>
        segment.hit ? (
          <mark className="bg-transparent font-semibold text-fg-strong" key={index}>
            {segment.text}
          </mark>
        ) : (
          <span key={index}>{segment.text}</span>
        )
      )}
    </>
  );
}

export function SearchAuthorLabel({
  author,
  agent,
  child,
}: {
  author: SearchAuthor;
  agent: string;
  child?: { title: string; agent: string };
}) {
  if (author === "operator") return <>You</>;
  if (typeof author === "object") return <>From {author.from}</>;
  return <AgentIdentityLabel name={child?.agent ?? agent} />;
}
