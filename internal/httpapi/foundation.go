package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"ops-platform/gen/api"
	"ops-platform/internal/auth"
	"ops-platform/internal/configregistry"
	"ops-platform/internal/jobtemplate"
	"ops-platform/internal/observability"
	"ops-platform/internal/persistence"
	"ops-platform/internal/policy"
	"ops-platform/internal/source"
	"ops-platform/internal/tenant"
)

// NewFoundationHandler composes the SP-03 management routes. Later domain APIs
// include the authorized SP-04 resource/evidence routes.
func NewFoundationHandler(pool persistence.TxBeginner, authenticator auth.AuthMiddleware, trust configregistry.SignatureVerifier, runtime *observability.Runtime) (http.Handler, error) {
	return NewFoundationHandlerWithSP04(pool, authenticator, trust, runtime, &SP04Handlers{Pool: pool})
}

func NewFoundationHandlerWithSP04(pool persistence.TxBeginner, authenticator auth.AuthMiddleware, trust configregistry.SignatureVerifier, runtime *observability.Runtime, sp04 *SP04Handlers) (http.Handler, error) {
	return NewFoundationHandlerWithNativeAuth(pool, authenticator, trust, runtime, sp04, nil)
}

// NewFoundationHandlerWithNativeAuth uses native cookie sessions when a fixed
// deployment explicitly enables that mode. Login is unauthenticated; all other
// native requests pass through the native middleware and its CSRF boundary.
func NewFoundationHandlerWithNativeAuth(pool persistence.TxBeginner, authenticator auth.AuthMiddleware, trust configregistry.SignatureVerifier, runtime *observability.Runtime, sp04 *SP04Handlers, nativeAuth *NativeAuthHandlers) (http.Handler, error) {
	return NewFoundationHandlerWithNativeMFA(pool, authenticator, trust, runtime, sp04, nativeAuth, nil)
}

// NewFoundationHandlerWithNativeMFA additionally wires the native MFA, step-up
// and recovery routes. P2-03 is only reachable through the formal Foundation
// composition, never through a test-only router.
func NewFoundationHandlerWithNativeMFA(pool persistence.TxBeginner, authenticator auth.AuthMiddleware, trust configregistry.SignatureVerifier, runtime *observability.Runtime, sp04 *SP04Handlers, nativeAuth *NativeAuthHandlers, nativeMFA *NativeMFAHandlers) (http.Handler, error) {
	if pool == nil || authenticator == nil || trust == nil || runtime == nil {
		return nil, errors.New("foundation persistence, authentication, trust and observability are required")
	}
	if sp04 == nil {
		sp04 = &SP04Handlers{Pool: pool}
	}
	tenantService, err := tenant.NewService(pool)
	if err != nil {
		return nil, err
	}
	tenantRouter, err := NewTenantAdminRouter(tenantService, pool)
	if err != nil {
		return nil, err
	}
	sourceService, err := source.NewService(pool, nil)
	if err != nil {
		return nil, err
	}
	sourceRouter, err := NewSourceAdminRouter(sourceService, pool, sp04.SourceConnections)
	if err != nil {
		return nil, err
	}
	modelConnections, err := NewModelConnectionAdminRouter(sp04, pool)
	if err != nil {
		return nil, err
	}
	notifications, err := NewNotificationAdminRouter(sp04.Notifications, pool)
	if err != nil {
		return nil, err
	}
	jobTemplateService, err := jobtemplate.NewService(pool)
	if err != nil {
		return nil, err
	}
	compiler, err := policy.NewBundleCompiler(trust)
	if err != nil {
		return nil, err
	}
	registryService, err := configregistry.NewService(pool, trust, compiler)
	if err != nil {
		return nil, err
	}
	registryRouter, err := NewConfigAdminRouter(registryService, pool)
	if err != nil {
		return nil, err
	}
	stepUp := IdempotencyMiddleware{
		Pool: pool,
		Resolve: func(r *http.Request) (persistence.Scope, error) {
			request, ok := auth.RequestContextFromContext(r.Context())
			if !ok {
				return persistence.Scope{}, auth.ErrUnauthenticated
			}
			return persistence.Scope{TenantID: request.TenantID, Subject: request.Subject, Operation: "create-step-up-session"}, nil
		},
		Authorize: func(r *http.Request, _ persistence.Scope) error {
			if !auth.HasRole(r.Context(), auth.Operator) && !auth.HasRole(r.Context(), auth.PlatformAdmin) {
				return auth.ErrForbidden
			}
			return nil
		},
	}.Wrap(http.HandlerFunc(createStepUpSession))
	if sp04.SP05 == nil {
		sp04.SP05 = &SP05Handlers{Pool: pool}
	}
	sp04.SP05.GraphAPI = sp04
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case nativeAuth != nil && r.URL.Path == "/api/v1/auth/login" && r.Method == http.MethodPost:
			nativeAuth.Login(w, r)
		case nativeAuth != nil && r.URL.Path == "/api/v1/auth/session" && r.Method == http.MethodGet:
			nativeAuth.Session(w, r)
		case nativeAuth != nil && r.URL.Path == "/api/v1/auth/logout" && r.Method == http.MethodPost:
			nativeAuth.Logout(w, r)
		case nativeAuth != nil && r.URL.Path == "/api/v1/auth/password:change" && r.Method == http.MethodPost:
			nativeAuth.ChangePassword(w, r)
		case nativeMFA != nil && (strings.HasPrefix(r.URL.Path, "/api/v1/auth/mfa") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/auth/step-up-challenges") ||
			(strings.HasPrefix(r.URL.Path, "/api/v1/admin/users/") && strings.HasSuffix(r.URL.Path, "/mfa:reset"))):
			nativeMFA.ServeHTTP(w, r)
		case nativeAuth != nil && (r.URL.Path == "/api/v1/admin/subject-mappings" || r.URL.Path == "/api/v1/admin/users" || strings.HasPrefix(r.URL.Path, "/api/v1/admin/users/") || strings.HasPrefix(r.URL.Path, adminRoleBindingsPath)):
			NativeUserHandlers{Pool: pool}.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/assistant/") && sp04.Assistant != nil:
			sp04.Assistant.ServeHTTP(w, r)
		case r.URL.Path == "/api/v1/knowledge/documents" || strings.HasPrefix(r.URL.Path, "/api/v1/knowledge/documents/"):
			sp04.SP05.serveCaseDrafts(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/audit-records"):
			sp04.serveAudit(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/metrics/"):
			sp04.serveMetrics(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/observability/"):
			sp04.serveObservation(w, r)
		case r.URL.Path == "/api/v1/overview" && r.Method == http.MethodGet:
			sp04.ServeHTTP(w, r)
		case r.URL.Path == "/api/v1/auth/session" && r.Method == http.MethodGet:
			getAuthSessionWithPool(pool, w, r)
		case sp04.Action != nil && (strings.HasPrefix(r.URL.Path, "/api/v1/commands:") || strings.HasPrefix(r.URL.Path, "/api/v1/command-executions") || strings.HasPrefix(r.URL.Path, "/api/v1/action-plans") || strings.HasPrefix(r.URL.Path, "/api/v1/admin/execution-profiles") || r.URL.Path == "/api/v1/admin/host-onboardings"):
			sp04.Action.ServeHTTP(w, r)
		case r.URL.Path == "/api/v1/capabilities" && r.Method == http.MethodGet:
			sp04.ServeCapabilities(w, r)
		case sp04.Investigation != nil && (strings.HasPrefix(r.URL.Path, "/api/v1/investigations/") || strings.HasSuffix(r.URL.Path, "/investigations")):
			sp04.Investigation.ServeHTTP(w, r)
		case r.URL.Path == "/api/v2/findings:ingest", strings.HasPrefix(r.URL.Path, "/api/v1/findings"), strings.HasPrefix(r.URL.Path, "/api/v1/incidents"):
			sp04.SP05.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/resources"), strings.HasPrefix(r.URL.Path, "/api/v1/evidence"), r.URL.Path == "/api/v1/diagnostic-graphs:build", r.URL.Path == "/api/v1/admin/legal-holds":
			sp04.ServeHTTP(w, r)
		case r.URL.Path == "/api/v1/auth/step-up-sessions" && r.Method == http.MethodPost:
			stepUp.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, adminTenantsPath), strings.HasPrefix(r.URL.Path, adminRoleBindingsPath):
			tenantRouter.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, adminSourcesPath), strings.HasPrefix(r.URL.Path, adminClustersPath):
			sourceRouter.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, adminModelConnectionsPath), strings.HasPrefix(r.URL.Path, adminModelConnectionTestsPath):
			modelConnections.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/admin/notification-channels"), strings.HasPrefix(r.URL.Path, "/api/v1/admin/notification-routes"), strings.HasPrefix(r.URL.Path, "/api/v1/admin/notification-deliveries"), strings.HasPrefix(r.URL.Path, "/api/v1/admin/silences"), strings.HasPrefix(r.URL.Path, "/api/v1/admin/alert-rule-links"), strings.HasPrefix(r.URL.Path, "/api/v1/admin/notification-suppressions"):
			notifications.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/job-templates"):
			(&JobTemplateHandlers{Service: *jobTemplateService}).ServeHTTP(w, r)
		case r.URL.Path == businessServicesPath || strings.HasPrefix(r.URL.Path, businessServicesPath+"/"):
			BusinessServiceHandlers{Pool: pool}.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/api/v1/admin/"):
			registryRouter.ServeHTTP(w, r)
		default:
			request, _ := auth.RequestContextFromContext(r.Context())
			writeTenantError(w, http.StatusNotFound, "NOT_FOUND", "endpoint is unavailable", false, request.RequestID)
		}
	})
	// Liveness and readiness are intentionally unauthenticated and data-free.
	// Kubernetes must be able to probe them before any tenant identity exists,
	// and the listener is bound before dependency initialisation completes, so a
	// successful probe also proves the serving loop started accepting requests.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	contractRouter, err := newContractRouter(dispatch)
	if err != nil {
		return nil, err
	}
	mux.Handle("/", authenticator.Middleware(contractRouter))
	return ObservabilityMiddleware(runtime.Logger, runtime.Metrics, runtime.Tracing)(mux), nil
}

func createStepUpSession(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeTenantError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "verified identity is required", false, "")
		return
	}
	body, err := decodeTenantBody(r)
	if err != nil || len(body) != 0 {
		writeTenantError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "step-up identity must come from verified claims", false, request.RequestID)
		return
	}
	tx, ok := TransactionFromContext(r.Context())
	if !ok {
		writeTenantError(w, http.StatusInternalServerError, "INTERNAL", "tenant transaction is unavailable", true, request.RequestID)
		return
	}
	session, err := auth.RecordStepUpSession(r.Context(), tx, request, uuid.Must(uuid.NewV7()), []string{auth.StepUpACRLevel2})
	if err != nil {
		writeTenantError(w, http.StatusForbidden, "STEP_UP_REQUIRED", "fresh Keycloak step-up is required", false, request.RequestID)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: api.StepUpSession{
		SessionId: session.SessionID.String(), ExpiresAt: session.CreatedAt.Add(auth.StepUpLifetime), LastUsedAt: session.LastUsedAt,
	}, RequestId: request.RequestID})
}
