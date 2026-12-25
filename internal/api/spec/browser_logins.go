package spec

import "github.com/compozy/compozy/internal/api/contract"

const (
	browserLoginsPath    = "/api/browser/logins"
	browserLoginSitesID  = "browserLoginImportSites"
	browserLoginSourceID = "browserLoginImportSourceProfiles"
	browserLoginImportID = "browserLoginImportStart"
	browserLoginRemoveID = "browserLoginImportRemove"
	browserImportRetired = " (deprecated, remove in v0.10.0). Use " + browserLoginsPath + "."
)

func browserLoginImportRoutes() []browserRoute {
	return []browserRoute{
		{
			httpMethodGet, browserLoginsPath, "browserLoginImportStatus",
			"Read the state of the imported logins. An agent reads only the coarse state.",
			AppAccessDenied, nil, contract.BrowserLoginImportStatus{},
		},
		{
			httpMethodPost, browserLoginsPath + "/source-profiles", browserLoginSourceID,
			"List the Chrome or Dia profiles of this Mac",
			AppAccessDenied, nil, contract.BrowserLoginImportProfiles{},
		},
		{
			httpMethodGet, browserLoginsPath + "/sites", browserLoginSitesID,
			"List the sites with logins in a Chrome or Dia profile",
			AppAccessDenied, nil, contract.BrowserLoginImportSites{},
		},
		{
			httpMethodPost, browserLoginsPath + "/import", browserLoginImportID,
			"Import logins from Chrome or Dia. Only an app window can start it.",
			AppAccessDenied, contract.BrowserLoginImportRequest{}, contract.BrowserLoginImportStatus{},
		},
		{
			httpMethodGet, browserLoginsPath + "/operations/{operation_id}", "browserLoginImportOperation",
			"Read the result of an import. The daemon keeps results until it stops.",
			AppAccessDenied, nil, contract.BrowserLoginImportOperation{},
		},
		{
			httpMethodPatch, browserLoginsPath, "browserLoginImportUpdate",
			"Change the sync of the imported logins or dismiss the offer",
			AppAccessDenied, contract.BrowserLoginImportUpdate{}, contract.BrowserLoginImportStatus{},
		},
		{
			httpMethodDelete, browserLoginsPath, browserLoginRemoveID,
			"Remove the imported logins from CompozyOS. The source browser does not change.",
			AppAccessDenied, nil, contract.BrowserLoginImportRemoval{},
		},
	}
}

func browserLoginParameters(operationID string) []ParameterSpec {
	source := queryParam("source", "Source browser: chrome or dia. The default is chrome.", false)
	switch operationID {
	case browserLoginSourceID:
		return []ParameterSpec{source}
	case browserLoginSitesID:
		return []ParameterSpec{source, queryParam("source_profile", "Source profile identifier", true)}
	case browserLoginRemoveID:
		return []ParameterSpec{boolQueryParam("outstanding", "Finish only the open removals. The import stays.")}
	case "browserLoginList":
		return []ParameterSpec{queryParam(specSessionIDKey, "Requester home session", true)}
	}
	return nil
}

// The minor release after the browser login import deletes these routes.
func browserDeprecatedImportRoutes() []browserRoute {
	const profile = browserWorkspacePath + "/browser-profiles/{id}"
	return []browserRoute{
		{
			httpMethodGet, "/api/browser/import-sources",
			"browserImportSources", "Browser import sources" + browserImportRetired,
			AppAccessDenied, nil, contract.BrowserImportSources{},
		},
		{
			httpMethodPost, profile + "/import",
			"browserProfileImport", "Browser profile import" + browserImportRetired,
			AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserImportResult{},
		},
		{
			httpMethodPost, profile + "/cookies/import-batch",
			"browserCookieBatch", "Browser cookie batch" + browserImportRetired,
			AppAccessDenied, contract.BrowserImportRequest{}, contract.BrowserCookieImportReport{},
		},
	}
}
