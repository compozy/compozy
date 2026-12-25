import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { Component, type ReactNode } from "react";

import { NoticeLine } from "./notice-row";
import type { TranscriptRow } from "./transcript-model";

interface PartBoundaryProps {
  row: TranscriptRow;
  onError(error: unknown): void;
  children: ReactNode;
}

interface PartBoundaryState {
  failed: boolean;
  /** The row of the last draw. New data gets a new try. */
  row: TranscriptRow;
}

/** Keeps a row that cannot draw from closing the session. The other rows stay. */
export class PartBoundary extends Component<PartBoundaryProps, PartBoundaryState> {
  state: PartBoundaryState = { failed: false, row: this.props.row };

  static getDerivedStateFromError(): Pick<PartBoundaryState, "failed"> {
    return { failed: true };
  }

  static getDerivedStateFromProps(
    props: PartBoundaryProps,
    state: PartBoundaryState
  ): PartBoundaryState | null {
    return props.row === state.row ? null : { failed: false, row: props.row };
  }

  componentDidCatch(error: unknown) {
    this.props.onError(error);
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return <FailedPart rowKey={this.props.row.key} />;
  }
}

function FailedPart({ rowKey }: { rowKey: string }) {
  const locale = useLocale();
  const text = m.mobile_transcript_part_failed({}, { locale });
  return (
    <NoticeLine
      row={{ kind: "notice", key: rowKey, tone: "info", text, count: 1, event: "part-failed" }}
    />
  );
}
