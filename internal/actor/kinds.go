package actor

// Kind identifies the authenticated principal class behind writes.
type Kind string

const (
	// KindHuman identifies a human principal writing through CLI, web, HTTP, or UDS surfaces.
	KindHuman Kind = "human"
	// KindAgentSession identifies a CompozyOS agent session principal.
	KindAgentSession Kind = "agent_session"
	// KindAutomation identifies daemon-owned automation flows.
	KindAutomation Kind = "automation"
	// KindExtension identifies an authenticated extension runtime principal.
	KindExtension Kind = "extension"
	// KindDaemon identifies daemon-owned system work.
	KindDaemon Kind = "daemon"
)

// OriginKind identifies the technical ingress surface that produced a domain write.
type OriginKind string

const (
	// OriginKindCLI identifies CLI ingress.
	OriginKindCLI OriginKind = "cli"
	// OriginKindWeb identifies web UI ingress.
	OriginKindWeb OriginKind = "web"
	// OriginKindUDS identifies local UDS ingress.
	OriginKindUDS OriginKind = "uds"
	// OriginKindHTTP identifies HTTP ingress.
	OriginKindHTTP OriginKind = "http"
	// OriginKindAutomation identifies automation ingress.
	OriginKindAutomation OriginKind = "automation"
	// OriginKindExtension identifies extension ingress.
	OriginKindExtension OriginKind = "extension"
	// OriginKindAgentSession identifies session tool-call ingress.
	OriginKindAgentSession OriginKind = "agent_session"
	// OriginKindDaemon identifies daemon-owned internal ingress.
	OriginKindDaemon OriginKind = "daemon"
)
