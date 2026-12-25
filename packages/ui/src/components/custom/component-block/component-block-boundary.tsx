import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/ui_content";
import { Component, type ReactNode } from "react";

import { TriangleAlert } from "../../../icons";
import { Marker } from "../marker";

interface Props {
  children: ReactNode;
  resetKey: unknown;
  className?: string;
  fallback?: ReactNode;
}

interface State {
  failed: boolean;
  resetKey: unknown;
}

function FailureLabel() {
  const locale = useLocale();
  return m.ui_content_could_not_show_this_component({}, { locale });
}

export class ComponentBlockBoundary extends Component<Props, State> {
  state: State = { failed: false, resetKey: this.props.resetKey };

  static getDerivedStateFromError(): Pick<State, "failed"> {
    return { failed: true };
  }

  static getDerivedStateFromProps(props: Props, state: State): State | null {
    if (Object.is(props.resetKey, state.resetKey)) return null;
    return { failed: false, resetKey: props.resetKey };
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      this.props.fallback ?? (
        <Marker
          className={this.props.className}
          icon={<TriangleAlert aria-hidden="true" />}
          tone="warning"
        >
          <FailureLabel />
        </Marker>
      )
    );
  }
}
