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
	opVaultPut         = "vault-put"
)

const (
	fieldArguments           = "arguments"
	fieldAwaitPromise        = "awaitPromise"
	fieldComponentName       = "component_name"
	fieldBackendNodeID       = "backendNodeId"
	fieldEnabled             = "enabled"
	fieldExecutionContextID  = "executionContextId"
	fieldExpression          = "expression"
	fieldFrameID             = "frameId"
	fieldFunctionDeclaration = "functionDeclaration"
	fieldImportConsentID     = "import_consent_id"
	fieldHeight              = "height"
	fieldKey                 = "key"
	fieldModifiers           = "modifiers"
	fieldName                = "name"
	fieldObjectGroup         = "objectGroup"
	fieldObjectID            = "objectId"
	fieldRequestID           = "requestId"
	fieldResponse            = "response"
	fieldReturnByValue       = "returnByValue"
	fieldRole                = "role"
	fieldSelector            = "selector"
	fieldSilent              = "silent"
	fieldSource              = "source"
	fieldTabID               = "tab_id"
	fieldTagName             = "tag_name"
	fieldText                = "text"
	fieldType                = "type"
	fieldURL                 = "url"
	fieldValue               = "value"
	fieldViewport            = "viewport"
	fieldWidth               = "width"
	fieldWorldName           = "worldName"
)

const (
	cdpFetchRequestPaused          = "Fetch.requestPaused"
	cdpFailRequest                 = "Fetch.failRequest"
	cdpCreateWorld                 = "Page.createIsolatedWorld"
	cdpDescribeNode                = "DOM.describeNode"
	cdpResolveNode                 = "DOM.resolveNode"
	cdpDispatchKeyEvent            = "Input.dispatchKeyEvent"
	cdpDispatchMouseEvent          = "Input.dispatchMouseEvent"
	cdpInsertText                  = "Input.insertText"
	cdpNetworkLoadingFailed        = "Network.loadingFailed"
	cdpNetworkRequestWillBeSent    = "Network.requestWillBeSent"
	cdpNetworkResponseReceived     = "Network.responseReceived"
	cdpPageFrameNavigated          = "Page.frameNavigated"
	cdpGetFrameTree                = "Page.getFrameTree"
	cdpPageNavigatedWithinDocument = "Page.navigatedWithinDocument"
	cdpCallFunctionOn              = "Runtime.callFunctionOn"
	cdpEvaluate                    = "Runtime.evaluate"
	cdpReleaseObject               = "Runtime.releaseObject"
	cdpTargetDetachedFromTarget    = "Target.detachedFromTarget"
	cdpKeyDown                     = "keyDown"
	cdpMouseMoved                  = "mouseMoved"
	cdpMouseReleased               = "mouseReleased"
	cdpMousePressed                = "mousePressed"
	cdpRawKeyDown                  = "rawKeyDown"
	cdpKeyUp                       = "keyUp"
)

const (
	DefaultStreamQuality = 85
	DefaultStreamFPS     = 30
)

const (
	inputTakeControl    = "take_control"
	inputReleaseControl = "release_control"
	inputWheel          = "wheel"
	inputSelectMenu     = "select_menu"
	inputProbe          = "probe"
	inputFrameCap       = "frame_cap"
	mouseButtonLeft     = "left"
)

const (
	roleButton  = "button"
	roleLink    = "link"
	roleTab     = "tab"
	roleTextbox = "textbox"
)

const (
	viewportPreset   = "preset"
	viewportFreeform = "freeform"
	viewportFill     = "fill"
)

const (
	loginPending      = "pending"
	loginDelivered    = "delivered"
	loginAcknowledged = "acknowledged"
)

const (
	logConsole = "console"
	logNetwork = "network"
)

const (
	profileDefault   = "default"
	profileAgents    = "compozy_agents"
	profileIncognito = "incognito"
)

const (
	userWorkspace       = "@user"
	userWorkspacePrefix = "user-"
	daemonID            = "daemon"
	schemeHTTP          = "http"
	schemeHTTPS         = "https"
	localhostName       = "localhost"
	blankURL            = "about:blank"
	targetPage          = "page"
	readinessNone       = "none"
	readinessDOM        = "domcontentloaded"
	readinessIdle       = "network_idle"
	defaultNavigationMS = 30000
	targetIFrame        = "iframe"
	resourceDocument    = "Document"
	mimePDF             = "application/pdf"
	mimeOctetStream     = "application/octet-stream"
	pngExtension        = ".png"
	jsonNull            = "null"
	mediaDownload       = "download"
	eventError          = "error"
)
