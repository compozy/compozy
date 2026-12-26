package remoteproto

// Mobile sign-in purposes. An enroll code creates a device. A reauth code only proves a fresh login.
const (
	MobilePurposeEnroll = "enroll"
	MobilePurposeReauth = "reauth"
)

// MobilePurposeHeader marks POST /v1/mobile/sign-in/apple as a re-authentication.
const MobilePurposeHeader = "X-Compozy-Purpose"

// AppUpdateRequired is an app compatibility error. It leaves the device enrollment intact.
const AppUpdateRequired = "app_update_required"

// Mobile device platforms.
const (
	MobilePlatformIOS     = "ios"
	MobilePlatformAndroid = "android"
)

// MobileDevice is the device description the app sends at enrollment.
type MobileDevice struct {
	PublicJWK JWK    `json:"public_jwk"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Model     string `json:"model,omitzero"`
}

// MobileTokenRequest redeems a one-time enroll code with its PKCE verifier.
type MobileTokenRequest struct {
	Code         string `json:"code"`
	CodeVerifier string `json:"code_verifier"`
	RedirectURI  string `json:"redirect_uri"`
	MobileDevice
}

// MobileAccount is the account summary of a mobile enrollment. The plan fields use AccountPlan.
type MobileAccount struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	AccountPlan
}

// MobileTokenResponse is the result of a mobile enrollment.
type MobileTokenResponse struct {
	DeviceEnrollResponse
	ExpiresAt int64         `json:"expires_at"`
	Account   MobileAccount `json:"account"`
}

// MobileReauthRequest redeems a one-time reauth code for the calling device's account.
type MobileReauthRequest struct {
	Code         string `json:"code"`
	CodeVerifier string `json:"code_verifier"`
	RedirectURI  string `json:"redirect_uri"`
}

// MobileReauthNext is the 202 body when the provider needs a second proof step.
type MobileReauthNext struct {
	Next   string `json:"next"`
	SentTo string `json:"sent_to,omitzero"`
}

// MobileReauthNextEmailCode is the second step for GitHub re-authentication.
const MobileReauthNextEmailCode = "email_code"

// MobileEmailCodeRequest carries the 6-digit code sent to the account email.
type MobileEmailCodeRequest struct {
	Code string `json:"code"`
}

// AppleFullName is the name Apple sends only on the first authorization.
type AppleFullName struct {
	Given  string `json:"given,omitzero"`
	Family string `json:"family,omitzero"`
}

// AppleSignInRequest is the native iOS Sign in with Apple result.
// A reauth request sends no device description.
type AppleSignInRequest struct {
	IdentityToken     string         `json:"identity_token"`
	AuthorizationCode string         `json:"authorization_code"`
	Nonce             string         `json:"nonce"`
	FullName          *AppleFullName `json:"full_name,omitzero"`
	PublicJWK         *JWK           `json:"public_jwk,omitzero"`
	Name              string         `json:"name,omitzero"`
	Platform          string         `json:"platform,omitzero"`
	Model             string         `json:"model,omitzero"`
}
