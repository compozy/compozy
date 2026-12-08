package actor

// Identity is the immutable server-derived actor identity attached to runtime writes.
type Identity struct {
	Kind Kind   `json:"kind"`
	Ref  string `json:"ref"`
}

// Ref is the neutral actor reference used by read-side filters.
type Ref struct {
	Kind Kind   `json:"kind"`
	Ref  string `json:"ref"`
}

// Origin is the immutable technical ingress context attached to runtime writes.
type Origin struct {
	Kind OriginKind `json:"kind"`
	Ref  string     `json:"ref"`
}

// Authority captures the domain permissions resolved for one authenticated principal.
type Authority struct {
	Read            bool `json:"read"`
	Write           bool `json:"write"`
	CreateGlobal    bool `json:"create_global"`
	CreateWorkspace bool `json:"create_workspace"`
}

// CallerScope carries daemon-derived caller ownership for scoped operations.
type CallerScope struct {
	UserProfileID string `json:"user_profile_id,omitempty"`
	SessionID     string `json:"session_id,omitempty"`
	WorkspaceID   string `json:"workspace_id,omitempty"`
	Operator      bool   `json:"operator,omitzero"`
}

// Context carries the authenticated principal, ingress origin, resolved authority, caller scope,
// and the explicit profile read lens used by scoped reads.
type Context struct {
	readOnly  bool
	Actor     Identity    `json:"actor"`
	Origin    Origin      `json:"origin"`
	Authority Authority   `json:"authority"`
	Scope     CallerScope `json:"scope"`
	ReadScope ReadScope   `json:"read_scope,omitzero"`
}

// WithReadOnly returns a copy of the actor context scoped to a read-only operation.
func (a Context) WithReadOnly() Context {
	a.readOnly = true
	return a
}

// IsReadOnly reports whether the actor context is scoped to a read-only operation.
func (a Context) IsReadOnly() bool {
	return a.readOnly
}
