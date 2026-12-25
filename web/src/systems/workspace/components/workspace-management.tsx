import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { Folder, Archive } from "@compozy/ui/icons";
import { Alert, AlertDescription, ListGroup, ListingRow, Spinner } from "@compozy/ui";
import { useArchivedWorkspaces, useWorkspaces } from "@/systems/workspace/hooks/use-workspaces";
import type { WorkspacePayload } from "@/systems/workspace/types";
import { WorkspaceProjectActions } from "./workspace-project-actions";

function ProjectRows({ projects }: { projects: WorkspacePayload[] }) {
  const locale = useLocale();

  return projects.map(project => (
    <ListingRow key={project.id} interactive={false}>
      <ListingRow.Icon>{project.archived_at ? <Archive /> : <Folder />}</ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>{project.name}</ListingRow.Name>
        <ListingRow.Description>{project.root_dir}</ListingRow.Description>
        {project.root_missing ? (
          <ListingRow.Description>
            {m.workspace_folder_not_found({}, { locale })}
          </ListingRow.Description>
        ) : null}
      </ListingRow.Main>
      <ListingRow.Trail>
        <WorkspaceProjectActions workspace={project} />
      </ListingRow.Trail>
    </ListingRow>
  ));
}

export function WorkspaceManagement() {
  const locale = useLocale();

  const active = useWorkspaces();
  const archived = useArchivedWorkspaces();
  if (active.isPending || archived.isPending)
    return <Spinner aria-label={m.workspace_loading_projects({}, { locale })} />;
  if (active.error || archived.error)
    return (
      <Alert variant="destructive">
        <AlertDescription>{active.error?.message ?? archived.error?.message}</AlertDescription>
      </Alert>
    );
  return (
    <div className="space-y-4" data-testid="workspace-management">
      <ListGroup label={m.workspace_active({}, { locale })} count={active.data.length}>
        <ProjectRows projects={active.data} />
      </ListGroup>
      <ListGroup label={m.workspace_archived({}, { locale })} count={archived.data.length}>
        {archived.data.length ? (
          <ProjectRows projects={archived.data} />
        ) : (
          <p className="px-4 py-3 text-muted-foreground">
            {m.workspace_no_archived_projects({}, { locale })}
          </p>
        )}
      </ListGroup>
    </div>
  );
}
