import { useState } from "react";

import {
  BranchGraph,
  HelpTip,
  type BranchGraphCommit,
  type ConflictMatrixColumn,
  type ConflictMatrixFile,
} from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import { IntegrationOverlapSection, IntegrationTechnicalDetails } from "./integration-parts";
import { findOverlappingFile, integrationStorySentence } from "./integration-story";

export interface IntegrationPreset {
  snapshot: SpecCycleSnapshot;
  commits: readonly BranchGraphCommit[];
  defaultExpandedId?: string | null;
  columns?: readonly ConflictMatrixColumn[];
  files?: readonly ConflictMatrixFile[];
  defaultResolved?: Record<string, string>;
}

function withAuthorAvatars(commits: readonly BranchGraphCommit[]): BranchGraphCommit[] {
  return commits.map(commit => ({
    ...commit,
    authorAvatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: commit.sourceBranch ?? commit.id }}
        label={commit.author ?? commit.title}
        quietIdle
        size={16}
        still
      />
    ),
  }));
}

/**
 * Integration tab (`spec-cycle-04-integration`): story sentence, read-only conductor
 * conflict status paired with visible `ConflictMatrix` when files overlap, always-visible
 * AffectUI `BranchGraph` history, and collapsed `Technical details`.
 */
export function IntegrationScreen({ preset }: { preset: IntegrationPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);
  const resolved = preset.defaultResolved ?? {};

  const commitsWithAvatars = withAuthorAvatars(preset.commits);

  const matrixFiles = preset.files?.map(file => ({
    ...file,
    resolvedBy: resolved[file.path] ?? file.resolvedBy,
  }));
  const overlap = findOverlappingFile(preset.files);
  const keptColumnId = overlap ? resolved[overlap.file.path] : undefined;
  const allResolved = Boolean(overlap && keptColumnId);
  const conflictCommit = preset.commits.find(c => c.status === "conflict") ?? null;

  return (
    <SpecWindow
      onPanelOpenChange={setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={preset.snapshot.files}
          onOpenChange={setFilesOpen}
          open={filesOpen}
          slug={preset.snapshot.slug}
          title={preset.snapshot.title}
        />
      }
      panel={
        <SpecCyclePanel
          activeTab="integration"
          onClose={() => setPanelOpen(false)}
          onOpenFiles={() => setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-integration flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-integration:px-6"
            data-testid="spec-integration-body"
          >
            <p
              className="m-0 text-body leading-relaxed text-fg"
              data-testid="spec-integration-story"
            >
              {integrationStorySentence(preset.snapshot, preset.commits, overlap, allResolved)}
            </p>

            <IntegrationOverlapSection
              columns={preset.columns}
              conflictCommit={conflictCommit}
              keptColumnId={keptColumnId}
              matrixFiles={matrixFiles}
              overlap={overlap}
            />

            <BranchGraph
              branch={preset.snapshot.integrationBranch}
              commits={commitsWithAvatars}
              defaultExpandedId={preset.defaultExpandedId}
              headerAccessory={
                <HelpTip label="About landed changes">
                  Each finished part branches off, gets tested, and lands onto the shared branch in
                  order (squashed into one clean commit). Click any row to inspect files and commit
                  details.
                </HelpTip>
              }
              headSha={preset.snapshot.integrationHead}
              title="Landed changes"
            />

            <IntegrationTechnicalDetails
              columns={preset.columns}
              files={preset.files}
              hasOverlap={overlap !== null}
              matrixFiles={matrixFiles}
              snapshot={preset.snapshot}
            />
          </div>
        </SpecCyclePanel>
      }
      panelOpen={panelOpen}
      snapshot={preset.snapshot}
    />
  );
}
