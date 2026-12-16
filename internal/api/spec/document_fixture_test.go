package spec

import (
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

var (
	sharedDocumentOnce sync.Once
	sharedDocument     *openapi3.T
	sharedDocumentErr  error
)

// sharedSpecDocument builds the canonical OpenAPI document once per test binary
// for read-only contract assertions. Callers must not mutate the returned document.
func sharedSpecDocument(t *testing.T) *openapi3.T {
	t.Helper()
	sharedDocumentOnce.Do(func() {
		sharedDocument, sharedDocumentErr = Document()
	})
	if sharedDocumentErr != nil {
		t.Fatalf("Document() error = %v", sharedDocumentErr)
	}
	return sharedDocument
}
