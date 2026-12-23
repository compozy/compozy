package cli

const browserRetiredImportWarning = "This command is deprecated. CompozyOS removes it in v0.10.0. " +
	"Start the import in the Browser app, then use compozy browser logins."

// The minor release after the browser login import deletes both operations.
func browserRetiredImport(op string) bool {
	return op == browserProfileImportOp || op == browserImportSourcesOp
}
