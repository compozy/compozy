import type { SessionSearchSegment } from "../../types";

/** Text with the matched words marked by weight and ink, not by a plate. */
export function SearchSegments({ segments }: { segments: readonly SessionSearchSegment[] }) {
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
