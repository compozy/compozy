import * as shell from "@compozy/i18n/messages/shell";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef } from "react";

import type { CmdPaletteDispatch } from "../hooks/use-cmd-palette-dispatch";
import type { OsPaletteSurfaceModel } from "../hooks/use-os-palette-surface";
import { paletteViewDefinition } from "../lib/palette-view-registry";
import { paletteBreadcrumb } from "../lib/palette-view-stack";
import type { WindowManagerRegisteredClientView } from "../lib/window-manager-types";
import { focusActivePaletteFrame } from "./os-command-palette-focus";
import { PaletteActionPanel } from "./os-palette-action-panel";
import { PaletteArgsBar } from "./os-palette-args-bar";
import { PaletteConfirmation } from "./os-palette-confirmation";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteRootFrame } from "./os-palette-root-frame";
import { OsPaletteViewStack } from "./os-palette-view-stack";

export interface OsPaletteSurfaceBodyProps {
  surface: OsPaletteSurfaceModel;
  client: WindowManagerRegisteredClientView | null;
  dispatch: CmdPaletteDispatch;
  onOpenChange: (open: boolean) => void;
}

/** Every pushed view, mounted, with only the last one on screen. */
function PaletteViewFrames({ client, dispatch, onOpenChange, surface }: OsPaletteSurfaceBodyProps) {
  const locale = useLocale();
  const { root, viewStack } = surface;
  const activeFrameRef = useRef<HTMLDivElement | null>(null);

  useLayoutEffect(() => {
    focusActivePaletteFrame(activeFrameRef.current);
  }, [viewStack.activeViewId, viewStack.stack.length]);

  const activeFrame = viewStack.stack.at(-1);
  return viewStack.stack.map((frame, depth) => {
    const path = viewStack.stack.slice(0, depth + 1).map(({ viewId }) => viewId);
    return (
      <div
        key={path.join("/")}
        hidden={frame !== activeFrame}
        ref={node => {
          if (frame === activeFrame) activeFrameRef.current = node;
        }}
      >
        <OsPaletteViewStack
          breadcrumb={paletteBreadcrumb(
            path.map(id => paletteViewDefinition(id, locale)?.title ?? id)
          )}
          client={client}
          dispatch={dispatch}
          initialSearch={frame.search}
          viewId={frame.viewId}
          onDismiss={() => onOpenChange(false)}
          onPop={viewStack.pop}
          openDomainRow={root.openDomainRow}
        />
      </div>
    );
  });
}

/** The list at rest, with the actions of the selected row. */
function PaletteRoot({ surface }: Pick<OsPaletteSurfaceBodyProps, "surface">) {
  const { panel, runAction, setPanelFilter, setPanelOpen } = surface.execution;
  return (
    <>
      <OsPaletteRootFrame
        contentRef={surface.contentRef}
        model={surface.root}
        pending={surface.pending}
        selected={surface.selected}
        values={surface.values}
        onSelectionChange={surface.onSelectionChange}
      />
      <PaletteActionPanel
        anchor={panel.anchor}
        filter={panel.filter}
        model={panel.model}
        open={panel.open}
        onFilterChange={setPanelFilter}
        onOpenChange={setPanelOpen}
        onRun={runAction}
      />
    </>
  );
}

/** The innermost thing that the palette shows: a step of a command, a view, or the root. */
export function OsPaletteSurfaceBody(props: OsPaletteSurfaceBodyProps) {
  const locale = useLocale();
  const { execution, viewStack } = props.surface;
  if (execution.mode === "confirm" && execution.confirm !== null) {
    return (
      <PaletteConfirmation
        confirmation={execution.confirm.confirmation}
        destructive={execution.confirm.destructive}
        invalidatedReason={execution.confirm.invalidatedReason}
        onCancel={execution.cancel}
        onConfirm={execution.confirmNow}
      />
    );
  }
  if (execution.mode === "args" && execution.args !== null) {
    return (
      <>
        <PaletteArgsBar
          state={execution.args}
          onChange={execution.changeArg}
          onSubmit={execution.submit}
        />
        <OsPaletteFooter
          canMove={execution.args.fields.some(field => field.type === "dropdown")}
          enterHint={m.shell_commands_run({}, { locale })}
          escHint={shell.shell_back({}, { locale })}
        />
      </>
    );
  }
  return viewStack.activeViewId === null ? (
    <PaletteRoot surface={props.surface} />
  ) : (
    <PaletteViewFrames {...props} />
  );
}
