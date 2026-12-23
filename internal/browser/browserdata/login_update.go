package browserdata

// LoginState is the import and the logins that one write transaction read.
type LoginState struct {
	Import LoginImport
	// Profiles has one entry for each selected browser profile. The records have no sealed value.
	Profiles map[string]LoginRows
}

// LoginUpdate changes the import and the logins of several browser profiles in one transaction.
type LoginUpdate struct {
	// Import replaces the stored row. Nil keeps it.
	Import *LoginImport
	// Profiles has one entry for each browser profile that changes.
	Profiles map[string]LoginWrites
}
