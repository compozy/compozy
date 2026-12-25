import { View } from "react-native";
import Animated from "react-native-reanimated";

import { DiffStat } from "@/components/ui";

import { ActivityLine } from "./activity-line";
import { Thought } from "./thought-row";
import { DETAIL_ENTER } from "./detail-enter";
import { ToolCallRow } from "./tool-call-row";
import { groupGlyph } from "./tool-glyph";
import type { WorkRow as WorkRowModel } from "./transcript-rows";
import { changedFiles, diffTotal } from "./work-summary";

export interface WorkRowProps {
  row: WorkRowModel;
  isOpen(key: string): boolean;
  onToggle(key: string): void;
}

/** Work in a row behind one line: "Edited 2 files", "Ran 6 commands · Read 4 files". */
export function WorkRow({ row, isOpen, onToggle }: WorkRowProps) {
  const calls = row.items.flatMap(item => (item.kind === "tool" ? [item.tool] : []));
  const files = changedFiles(calls);
  const total = diffTotal(files);
  const open = isOpen(row.key);
  return (
    <View>
      <ActivityLine
        icon={groupGlyph(calls)}
        live={row.live}
        label={row.label}
        open={open}
        onToggle={() => onToggle(row.key)}
        trailing={files.length > 0 && !total.partial && <DiffStat {...total} />}
      />
      {open && (
        <Animated.View entering={DETAIL_ENTER} className="border-l border-line pl-3">
          {row.items.map(item =>
            item.kind === "tool" ? (
              <ToolCallRow
                key={item.key}
                tool={item.tool}
                open={isOpen(item.key)}
                onToggle={() => onToggle(item.key)}
              />
            ) : (
              <Thought
                key={item.key}
                text={item.text}
                active={item.active}
                open={isOpen(item.key)}
                onToggle={() => onToggle(item.key)}
              />
            )
          )}
        </Animated.View>
      )}
    </View>
  );
}
