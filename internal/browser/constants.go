package browser

const (
	actionClick         = "click"
	actionDoubleClick   = "double_click"
	actionHover         = "hover"
	actionFill          = "fill"
	actionType          = "type"
	actionSelect        = "select"
	actionDrag          = "drag"
	actionPress         = "press"
	actionScroll        = "scroll"
	actionResize        = "resize"
	actionSetAppearance = "set_appearance"
	actionUpload        = "upload"
	actionDialog        = "dialog"
)

const (
	opAct              = "act"
	opAnnotationCommit = "annotation-commit"
	opClose            = "close"
	opControl          = "control"
	opCookieBatch      = "cookie-batch"
	opImportSources    = "import-sources"
	opLoginAck         = "login-ack"
	opLoginResolve     = "login-resolve"
	opNavigate         = "navigate"
	opOpen             = "open"
	opProfileClear     = "profile-clear"
	opProfileCreate    = "profile-create"
	opProfileDelete    = "profile-delete"
	opProfileImport    = "profile-import"
	opProfiles         = "profiles"
	opRelayTicket      = "relay-ticket"
	opRequestLogin     = "request-login"
	opRuntime          = "runtime"
	opSaveScreenshot   = "save_screenshot"
	opStatus           = "status"
	opVaultDelete      = "vault-delete"
	opVaultPolicies    = "vault-policies"
)

const (
	fieldArguments           = "arguments"
	fieldBackendNodeID       = "backendNodeId"
	fieldExpression          = "expression"
	fieldFunctionDeclaration = "functionDeclaration"
	fieldHeight              = "height"
	fieldKey                 = "key"
	fieldModifiers           = "modifiers"
	fieldObjectGroup         = "objectGroup"
	fieldObjectID            = "objectId"
	fieldRequestID           = "requestId"
	fieldResponse            = "response"
	fieldReturnByValue       = "returnByValue"
	fieldSilent              = "silent"
	fieldTabID               = "tab_id"
	fieldText                = "text"
	fieldType                = "type"
	fieldValue               = "value"
	fieldViewport            = "viewport"
	fieldWidth               = "width"
)

const (
	cdpFetchRequestPaused          = "Fetch.requestPaused"
	cdpNetworkLoadingFailed        = "Network.loadingFailed"
	cdpNetworkResponseReceived     = "Network.responseReceived"
	cdpPageFrameNavigated          = "Page.frameNavigated"
	cdpPageNavigatedWithinDocument = "Page.navigatedWithinDocument"
	cdpTargetDetachedFromTarget    = "Target.detachedFromTarget"
	cdpRawKeyDown                  = "rawKeyDown"
	cdpKeyUp                       = "keyUp"
)

const (
	inputTakeControl    = "take_control"
	inputReleaseControl = "release_control"
	inputWheel          = "wheel"
)

const (
	viewportPreset   = "preset"
	viewportFreeform = "freeform"
	viewportFill     = "fill"
)

const (
	loginPending      = "pending"
	loginAcknowledged = "acknowledged"
)

const (
	logConsole = "console"
	logNetwork = "network"
)

const (
	profileDefault   = "default"
	profileIncognito = "incognito"
)

const (
	userWorkspace    = "@user"
	daemonID         = "daemon"
	schemeHTTP       = "http"
	schemeHTTPS      = "https"
	blankURL         = "about:blank"
	targetIFrame     = "iframe"
	resourceDocument = "Document"
	mimePDF          = "application/pdf"
	mediaDownload    = "download"
	eventError       = "error"
)
