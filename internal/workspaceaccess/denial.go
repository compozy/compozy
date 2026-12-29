package workspaceaccess

// Denial names the decision-chain branch that refused an access request.
type Denial string

const (
	// DenialInvalid covers structural, lookup, and unknown-state failures.
	DenialInvalid Denial = "invalid"
	// DenialNotAgentSession covers non-operator actors that are not agent sessions.
	DenialNotAgentSession Denial = "not_agent_session"
	// DenialModeDenyAll is the deny-all permission mode, which never crosses.
	DenialModeDenyAll Denial = "mode_deny_all"
	// DenialConsentRequired is an approve-reads crossing without a recorded operator answer.
	DenialConsentRequired Denial = "consent_required"
	// DenialConsentRejected is an approve-reads crossing the operator rejected for the session.
	DenialConsentRejected Denial = "consent_rejected"
	// DenialFolders protects an authored list, including an empty list.
	DenialFolders Denial = "folders"
)

// DenialMessage keeps the owner of a named session private.
func DenialMessage(decision Decision) string {
	return DenialMessageFor(decision, "this place")
}

// DenialMessageFor uses only a place the caller already knows.
func DenialMessageFor(decision Decision, place string) string {
	switch decision.Denial {
	case DenialModeDenyAll:
		return "This session's level is Deny all. It never leaves its project. Ask the operator to change the level."
	case DenialConsentRequired:
		return "This session needs the operator's approval. Use a native tool to request access."
	case DenialConsentRejected:
		return "The operator refused " + place + " for this session."
	case DenialFolders:
		folders := decision.Folders
		if folders == "" {
			folders = "[]"
		}
		return "This session is limited to the folders " + folders +
			". Ask its parent or the operator for a session without that limit."
	default:
		return DenialHint
	}
}
