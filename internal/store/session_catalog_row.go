package store

// SessionCatalogRow keeps the saved projection and facts that depend on other tables.
type SessionCatalogRow struct {
	SessionInfo
	ParentID, RootID                                                       string
	Kind                                                                   LineageKind
	Badge, FamilyRootID                                                    string
	FolderID, PlacementProfileID                                           string
	FolderRank, Position, PinPosition                                      int
	Branch                                                                 string
	OpenPRRepos, OpenLinkRepos                                             []string
	PendingInput, HiddenMove, AttentionCandidate                           bool
	AutomationInitiator, AutomationRun, AutomationFinishedRun, HumanPrompt bool
	TerminalApprovals                                                      int
}

type SessionInstanceMain struct {
	ID, ProfileID, WorkspaceID string
}

// SessionDeletedDerivation preserves visibility and thread membership across a deleted session.
type SessionDeletedDerivation struct {
	SourceID, ChildID, WorkspaceID, ProfileID string
	Kind                                      LineageKind
}
