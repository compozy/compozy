package diagnosticcontract

// Provider proxy diagnostic codes shared across ACP, pre-start, API, and CLI surfaces.
const (
	CodeProviderProxyAddressNotAllowed      = "provider_proxy_address_not_allowed"
	CodeProviderProxyPrivateHTTPAckRequired = "provider_proxy_private_http_acknowledgement_required"
	CodeProviderProxyAccountNotFound        = "provider_proxy_account_not_found"
	CodeProviderProxyAccountRecheckInelig   = "provider_proxy_account_recheck_ineligible"
	CodeProviderProxyAgentUnsupported       = "provider_proxy_agent_unsupported"
	CodeProviderProxyClientKeyRefused       = "provider_proxy_client_key_refused"
	CodeProviderProxyManagementKeyMissing   = "provider_proxy_management_key_missing"
	CodeProviderProxyManagementKeyRefused   = "provider_proxy_management_key_refused"
	CodeProviderProxyNoAccount              = "provider_proxy_no_account"
	CodeProviderProxyOperatorOnly           = "provider_proxy_operator_only"
	CodeProviderProxyProviderUnsupported    = "provider_proxy_provider_unsupported"
	CodeProviderProxyUnreachable            = "provider_proxy_unreachable"
	CodeProviderProxyUpdateRequired         = "provider_proxy_update_required"
)

var providerProxyDiagnosticCodeSpecs = []DiagnosticCodeSpec{
	{Code: CodeProviderProxyAddressNotAllowed, Category: CategoryProvider},
	{Code: CodeProviderProxyPrivateHTTPAckRequired, Category: CategoryProvider},
	{Code: CodeProviderProxyAccountNotFound, Category: CategoryProvider},
	{Code: CodeProviderProxyAccountRecheckInelig, Category: CategoryProvider},
	{Code: CodeProviderProxyAgentUnsupported, Category: CategoryProvider},
	{Code: CodeProviderProxyClientKeyRefused, Category: CategoryProvider},
	{Code: CodeProviderProxyManagementKeyMissing, Category: CategoryProvider},
	{Code: CodeProviderProxyManagementKeyRefused, Category: CategoryProvider},
	{Code: CodeProviderProxyNoAccount, Category: CategoryProvider},
	{Code: CodeProviderProxyOperatorOnly, Category: CategoryProvider},
	{Code: CodeProviderProxyProviderUnsupported, Category: CategoryProvider},
	{Code: CodeProviderProxyUnreachable, Category: CategoryProvider},
	{Code: CodeProviderProxyUpdateRequired, Category: CategoryProvider},
}

func allDiagnosticCodeSpecs() []DiagnosticCodeSpec {
	size := len(diagnosticCodeSpecs) + len(alwaysOnDiagnosticCodeSpecs) + len(providerProxyDiagnosticCodeSpecs)
	specs := make([]DiagnosticCodeSpec, 0, size)
	specs = append(specs, diagnosticCodeSpecs...)
	specs = append(specs, alwaysOnDiagnosticCodeSpecs...)
	specs = append(specs, providerProxyDiagnosticCodeSpecs...)
	return specs
}
