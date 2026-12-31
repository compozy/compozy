package diagnosticcontract

// Provider proxy diagnostic codes shared across ACP, pre-start, API, and CLI surfaces.
const (
	CodeProviderProxyAddressNotAllowed      = "provider_proxy_address_not_allowed"
	CodeProviderProxyPrivateHTTPAckRequired = "provider_proxy_private_http_acknowledgement_required"
	CodeProviderProxyAgentUnsupported       = "provider_proxy_agent_unsupported"
	CodeProviderProxyClientKeyRefused       = "provider_proxy_client_key_refused"
	CodeProviderProxyManagementKeyRefused   = "provider_proxy_management_key_refused"
	CodeProviderProxyNoAccount              = "provider_proxy_no_account"
	CodeProviderProxyOperatorOnly           = "provider_proxy_operator_only"
	CodeProviderProxyProviderUnsupported    = "provider_proxy_provider_unsupported"
	CodeProviderProxyUnreachable            = "provider_proxy_unreachable"
	CodeProviderProxyUpdateRequired         = "provider_proxy_update_required"
)

var providerProxyDiagnosticCodeSpecs = []DiagnosticCodeSpec{
	{Code: CodeProviderProxyAddressNotAllowed, Category: CategoryProvider},
	{Code: CodeProviderProxyPrivateHTTPAcknowledgementRequired, Category: CategoryProvider},
	{Code: CodeProviderProxyAgentUnsupported, Category: CategoryProvider},
	{Code: CodeProviderProxyClientKeyRefused, Category: CategoryProvider},
	{Code: CodeProviderProxyManagementKeyRefused, Category: CategoryProvider},
	{Code: CodeProviderProxyNoAccount, Category: CategoryProvider},
	{Code: CodeProviderProxyOperatorOnly, Category: CategoryProvider},
	{Code: CodeProviderProxyProviderUnsupported, Category: CategoryProvider},
	{Code: CodeProviderProxyUnreachable, Category: CategoryProvider},
	{Code: CodeProviderProxyUpdateRequired, Category: CategoryProvider},
}

func allDiagnosticCodeSpecs() []DiagnosticCodeSpec {
	specs := make([]DiagnosticCodeSpec, 0, len(diagnosticCodeSpecs)+len(providerProxyDiagnosticCodeSpecs))
	specs = append(specs, diagnosticCodeSpecs...)
	specs = append(specs, providerProxyDiagnosticCodeSpecs...)
	return specs
}
