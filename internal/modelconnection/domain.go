// Package modelconnection stores the four-field model service connections and
// keeps saved, reachable, admitted and business-success states strictly apart.
package modelconnection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/modelprofile"
)

var (
	ErrInvalidInput        = errors.New("model connection input is invalid")
	ErrRevisionConflict    = errors.New("model connection revision conflicts")
	ErrDuplicateConnection = errors.New("model connection already exists")
	ErrNotFound            = errors.New("model connection was not found")
	ErrTestFailed          = errors.New("model connection test failed")
	ErrSealedCredential    = errors.New("model credential backend is unavailable")
	ErrContextRequired     = errors.New("model context window could not be measured and must be entered")
)

var modelIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)

// Connection mirrors platform.model_connections. CredentialEnvelope is the only
// place the key exists and it is a Transit envelope; no field ever echoes it.
type Connection struct {
	TenantID                  uuid.UUID
	ConnectionID              uuid.UUID
	BaseURL                   string
	ModelID                   string
	ContextValue              *int
	ContextSource             string
	ProviderReportedMax       *int
	CredentialEnvelope        platformcrypto.Envelope
	CredentialRevision        int64
	Enabled                   bool
	ConnectionState           string
	ConnectionCheckedAt       *time.Time
	ConnectionFailureCode     *string
	LastTestID                uuid.NullUUID
	AdmissionState            string
	AdmissionEvidenceDigest   *string
	AdmissionProfileReference *string
	AdmissionEvaluatedAt      *time.Time
	CreatedBy                 string
	UpdatedBy                 string
	Revision                  int64
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// Check is one named observation of a test receipt. Detail carries no secret.
type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// TestReceipt mirrors platform.model_connection_tests.
type TestReceipt struct {
	TenantID              uuid.UUID
	TestID                uuid.UUID
	ConnectionID          uuid.UUID
	State                 string
	TaskProtocolSupported *bool
	Checks                []Check
	FailureCode           *string
	TriggeredBy           string
	TestedAt              time.Time
}

// ValidateBaseURL enforces the frozen assistant model address rules: an
// OpenAI-compatible /v1 endpoint on a private, loopback or in-cluster address,
// plus the exact trusted DeepSeek endpoint already admitted by Profile v2.
// Userinfo, redirects, query and fragment cannot broaden that exception.
func ValidateBaseURL(raw string) error {
	value := strings.TrimSpace(raw)
	if value == "https://api.deepseek.com/v1" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/v1" || strings.ContainsAny(value, "?#") {
		return fmt.Errorf("%w: 服务地址必须是内网或 .svc.cluster.local 的 /v1 地址，且不能包含账号、密钥或查询参数", ErrInvalidInput)
	}
	ip := net.ParseIP(u.Hostname())
	if (ip == nil || (!ip.IsPrivate() && !ip.IsLoopback())) && !strings.HasSuffix(u.Hostname(), ".svc.cluster.local") {
		return fmt.Errorf("%w: 服务地址必须是内网或 .svc.cluster.local 的 /v1 地址", ErrInvalidInput)
	}
	return nil
}

// ValidateRoute keeps the hosted exception bound to its one approved model.
func ValidateRoute(baseURL, modelID string) error {
	if err := ValidateBaseURL(baseURL); err != nil {
		return err
	}
	if err := ValidateModelID(modelID); err != nil {
		return err
	}
	if strings.TrimSpace(baseURL) == "https://api.deepseek.com/v1" && strings.TrimSpace(modelID) != "deepseek-flash" {
		return fmt.Errorf("%w: 受信 DeepSeek 地址仅支持 deepseek-flash", ErrInvalidInput)
	}
	return nil
}

func ValidateModelID(value string) error {
	if !modelIDPattern.MatchString(strings.TrimSpace(value)) {
		return fmt.Errorf("%w: 请输入有效的模型 ID", ErrInvalidInput)
	}
	return nil
}

func ValidateContextWindow(value *int) error {
	if value != nil && (*value < 1024 || *value > 1000000) {
		return fmt.Errorf("%w: 上下文长度应为 1,024 至 1,000,000 的整数，或留空自动识别", ErrInvalidInput)
	}
	return nil
}

// EvaluateAdmission projects the admission columns against the deployment-
// frozen admitted material. A saved row can never manufacture admission: only
// an exact endpoint and model match within the frozen context limit is
// admitted, and both the evidence digest and the profile reference come from
// that frozen profile. Everything else stays unknown with no reference, so it
// cannot look runnable no matter how many connection tests passed.
func (c *Connection) EvaluateAdmission(frozen *modelprofile.Profile, now time.Time) {
	c.AdmissionState = "unknown"
	c.AdmissionEvidenceDigest = nil
	c.AdmissionProfileReference = nil
	c.AdmissionEvaluatedAt = &now
	if frozen == nil || frozen.AdmissionState != "admitted" || frozen.AdmissionEvidenceDigest == "" {
		return
	}
	if c.BaseURL == frozen.BaseURL && c.ModelID == frozen.ModelID &&
		(c.ContextValue == nil || *c.ContextValue <= frozen.ContextWindow) {
		reference := frozen.Reference()
		evidence := frozen.AdmissionEvidenceDigest
		c.AdmissionState = "admitted"
		c.AdmissionEvidenceDigest = &evidence
		c.AdmissionProfileReference = &reference
	}
}

// CredentialSealer stores the API key as an object-bound envelope. The
// unavailable implementation fails closed instead of storing plaintext.
type CredentialSealer interface {
	Seal(ctx context.Context, tenantID, connectionID uuid.UUID, apiKey []byte) (platformcrypto.Envelope, error)
	Open(ctx context.Context, tenantID, connectionID uuid.UUID, envelope platformcrypto.Envelope) ([]byte, error)
}

type protectorSealer struct{ protector platformcrypto.Protector }

func (s protectorSealer) Seal(ctx context.Context, tenantID, connectionID uuid.UUID, apiKey []byte) (platformcrypto.Envelope, error) {
	return s.protector.Seal(ctx, tenantID, connectionID, apiKey)
}

func (s protectorSealer) Open(ctx context.Context, tenantID, connectionID uuid.UUID, envelope platformcrypto.Envelope) ([]byte, error) {
	return s.protector.Open(ctx, tenantID, connectionID, envelope)
}

// SealerFromProtector adapts any Protector; a nil protector stays unavailable.
func SealerFromProtector(protector platformcrypto.Protector) CredentialSealer {
	if protector == nil {
		return UnavailableSealer{}
	}
	return protectorSealer{protector: protector}
}

// UnavailableSealer rejects every use so a deployment without a configured
// backend never persists or transmits a plaintext key by accident.
type UnavailableSealer struct{}

func (UnavailableSealer) Seal(context.Context, uuid.UUID, uuid.UUID, []byte) (platformcrypto.Envelope, error) {
	return platformcrypto.Envelope{}, ErrSealedCredential
}

func (UnavailableSealer) Open(context.Context, uuid.UUID, uuid.UUID, platformcrypto.Envelope) ([]byte, error) {
	return nil, ErrSealedCredential
}

// VaultPathRef is the contract-visible opaque credential reference.
func VaultPathRef(connectionID uuid.UUID) string {
	return "secret://model/" + connectionID.String()
}
