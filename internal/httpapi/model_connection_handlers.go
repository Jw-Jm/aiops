package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ops-platform/gen/api"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	"ops-platform/internal/contract"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/modelprofile"
	"ops-platform/internal/persistence"
)

const (
	adminModelConnectionsPath     = "/api/v1/admin/model-connections"
	adminModelConnectionTestsPath = "/api/v1/admin/model-connection-tests"
	modelConnectionContract       = "https://ops.local/schemas/ui-v12-model/v1#/$defs/"
)

// ModelConnectionAdminHandlers serves the four-field model connection
// management routes. Writes require the native step-up bound to the exact
// request body through newTenantAdminStepUpIdempotency, and every connection
// state comes from a real bounded probe rather than from the save itself.
type ModelConnectionAdminHandlers struct {
	pool      persistence.TxBeginner
	sealer    modelconnection.CredentialSealer
	admission func() *modelprofile.Profile
	createH   http.Handler
	updateH   http.Handler
	testH     http.Handler
}

func NewModelConnectionAdminRouter(sp04 *SP04Handlers, pool persistence.TxBeginner) (*ModelConnectionAdminHandlers, error) {
	if pool == nil {
		return nil, errors.New("model connection pool is required")
	}
	if sp04 == nil {
		sp04 = &SP04Handlers{}
	}
	sealer := sp04.ModelCredentialSealer
	if sealer == nil {
		sealer = modelconnection.UnavailableSealer{}
	}
	h := &ModelConnectionAdminHandlers{
		pool:      pool,
		sealer:    sealer,
		admission: func() *modelprofile.Profile { return sp04.ModelAdmissionProfile },
	}
	role := auth.RequireRole(auth.PlatformAdmin)
	h.createH = role(newTenantAdminStepUpIdempotency(pool, "create-model-connection")(http.HandlerFunc(h.create)))
	h.updateH = role(newTenantAdminStepUpIdempotency(pool, "update-model-connection")(http.HandlerFunc(h.update)))
	h.testH = role(newTenantAdminStepUpIdempotency(pool, "test-model-connection")(http.HandlerFunc(h.test)))
	return h, nil
}

func (h *ModelConnectionAdminHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case r.URL.Path == adminModelConnectionsPath && r.Method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.list)).ServeHTTP(w, r)
	case r.URL.Path == adminModelConnectionsPath && r.Method == http.MethodPost:
		h.createH.ServeHTTP(w, r)
	case strings.HasPrefix(r.URL.Path, adminModelConnectionsPath+"/") && r.Method == http.MethodPatch:
		h.updateH.ServeHTTP(w, r)
	case strings.HasPrefix(r.URL.Path, adminModelConnectionsPath+"/") && strings.HasSuffix(r.URL.Path, ":test") && r.Method == http.MethodPost:
		h.testH.ServeHTTP(w, r)
	case strings.HasPrefix(r.URL.Path, adminModelConnectionTestsPath+"/") && r.Method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.getTest)).ServeHTTP(w, r)
	default:
		request, _ := auth.RequestContextFromContext(r.Context())
		writeModelError(w, http.StatusNotFound, "NOT_FOUND", "endpoint is unavailable", request.RequestID)
	}
}

type modelCredentialUpdate struct {
	Action string `json:"action"`
	APIKey string `json:"apiKey"`
}

type modelConnectionUpsertBody struct {
	BaseURL          string                `json:"baseURL"`
	ModelID          string                `json:"modelID"`
	ContextWindow    *int                  `json:"contextWindow"`
	Credential       modelCredentialUpdate `json:"credential"`
	ExpectedRevision *int64                `json:"expectedRevision"`
	Enabled          *bool                 `json:"enabled"`
}

func decodeModelBody(w http.ResponseWriter, r *http.Request, fragment string, request auth.RequestContext) (modelConnectionUpsertBody, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxIdempotentRequestBody+1))
	if err != nil || len(raw) > maxIdempotentRequestBody {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "request body is invalid", request.RequestID)
		return modelConnectionUpsertBody{}, false
	}
	if contract.Validate(modelConnectionContract+fragment, raw) != nil {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "模型连接请求不合法", request.RequestID)
		return modelConnectionUpsertBody{}, false
	}
	var body modelConnectionUpsertBody
	if json.Unmarshal(raw, &body) != nil {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "request body is invalid", request.RequestID)
		return modelConnectionUpsertBody{}, false
	}
	return body, true
}

func (h *ModelConnectionAdminHandlers) list(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", "")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "limit is invalid", request.RequestID)
			return
		}
		limit = value
	}
	var after *uuid.UUID
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "cursor is invalid", request.RequestID)
			return
		}
		after = &id
	}
	var connections []modelconnection.Connection
	err := persistence.WithTenantTx(r.Context(), h.pool, request.TenantID, func(tx pgx.Tx) error {
		var err error
		connections, err = modelconnection.List(r.Context(), tx, request.TenantID, after, limit)
		return err
	})
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	meta := api.PageEnvelope_Meta{}
	if len(connections) > limit {
		connections = connections[:limit]
		next := connections[len(connections)-1].ConnectionID.String()
		meta.NextCursor = &next
	}
	data := make([]interface{}, 0, len(connections))
	for index := range connections {
		data = append(data, h.connectionView(r, &connections[index]))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: meta, RequestId: request.RequestID})
}

// connectionView projects one row; lastTest is read through the request
// transaction when the row was just written inside it.
func (h *ModelConnectionAdminHandlers) connectionView(r *http.Request, c *modelconnection.Connection) map[string]any {
	var lastTest any
	if c.LastTestID.Valid {
		load := func(q modelconnection.Querier) error {
			receipt, err := modelconnection.LastTest(r.Context(), q, c.TenantID, c.LastTestID)
			if receipt != nil {
				lastTest = testView(*receipt)
			}
			return err
		}
		if tx, ok := TransactionFromContext(r.Context()); ok {
			_ = load(tx)
		} else {
			_ = persistence.WithTenantTx(r.Context(), h.pool, c.TenantID, func(tx pgx.Tx) error { return load(tx) })
		}
	}
	contextWindow := map[string]any{"value": nil, "source": c.ContextSource, "providerReportedMax": c.ProviderReportedMax}
	if c.ContextValue != nil {
		contextWindow["value"] = *c.ContextValue
	}
	var admissionEvidence, admissionReference any
	if c.AdmissionEvidenceDigest != nil {
		admissionEvidence = *c.AdmissionEvidenceDigest
	}
	if c.AdmissionProfileReference != nil {
		admissionReference = *c.AdmissionProfileReference
	}
	var admissionTasks any
	if c.AdmissionState == "admitted" {
		if frozen := h.admission(); frozen != nil {
			admissionTasks = frozen.TaskKinds
		}
	}
	return map[string]any{
		"connectionId":  c.ConnectionID,
		"revision":      c.Revision,
		"baseURL":       c.BaseURL,
		"modelID":       c.ModelID,
		"contextWindow": contextWindow,
		"credential": map[string]any{
			"store": "openbao", "vaultPathRef": modelconnection.VaultPathRef(c.ConnectionID), "configured": true,
		},
		"connection": map[string]any{
			"state": c.ConnectionState, "checkedAt": c.ConnectionCheckedAt, "failureCode": c.ConnectionFailureCode,
		},
		"admission": map[string]any{
			"state": c.AdmissionState, "evidenceDigest": admissionEvidence,
			"profileReference": admissionReference, "evaluatedAt": c.AdmissionEvaluatedAt,
			"taskKinds": admissionTasks,
		},
		"enabled":   c.Enabled,
		"lastTest":  lastTest,
		"updatedAt": c.UpdatedAt,
	}
}

func testView(t modelconnection.TestReceipt) map[string]any {
	return map[string]any{
		"testId": t.TestID, "connectionId": t.ConnectionID, "connectionState": t.State,
		"protocol": map[string]any{"detected": "openai_compatible", "taskProtocolSupported": t.TaskProtocolSupported},
		"checks":   t.Checks, "testedAt": t.TestedAt,
	}
}

func (h *ModelConnectionAdminHandlers) create(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", "")
		return
	}
	tx, ok := TransactionFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusInternalServerError, "INTERNAL", "model connection transaction is unavailable", request.RequestID)
		return
	}
	body, ok := decodeModelBody(w, r, "connectionUpsertRequest", request)
	if !ok {
		return
	}
	if body.Credential.Action != "replace" {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "新接入必须输入新的 API Key。", request.RequestID)
		return
	}
	if err := validateModelConnectionInput(body); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	outcome := modelconnection.Probe(r.Context(), body.BaseURL, body.ModelID, body.Credential.APIKey, body.ContextWindow)
	if outcome.State != "passed" {
		writeTestFailed(w, request, outcome)
		return
	}
	value, source, err := adoptContext(body.ContextWindow, outcome.ProviderContextMax)
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	connectionID := uuid.Must(uuid.NewV7())
	envelope, err := h.sealer.Seal(r.Context(), request.TenantID, connectionID, []byte(body.Credential.APIKey))
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	now := time.Now()
	connection := modelconnection.Connection{
		TenantID: request.TenantID, ConnectionID: connectionID,
		BaseURL: strings.TrimSpace(body.BaseURL), ModelID: strings.TrimSpace(body.ModelID),
		ContextValue: value, ContextSource: source, ProviderReportedMax: outcome.ProviderContextMax,
		CredentialEnvelope: envelope, CredentialRevision: 1,
		Enabled: true, ConnectionState: "passed", ConnectionCheckedAt: &now,
		LastTestID: uuid.NullUUID{UUID: uuid.Must(uuid.NewV7()), Valid: true},
		CreatedBy:  request.Subject, UpdatedBy: request.Subject, Revision: 1,
	}
	connection.EvaluateAdmission(h.admission(), now)
	if err = modelconnection.Insert(r.Context(), tx, connection); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if err = modelconnection.InsertTest(r.Context(), tx, modelconnection.TestReceipt{
		TenantID: connection.TenantID, TestID: connection.LastTestID.UUID, ConnectionID: connectionID,
		State: outcome.State, TaskProtocolSupported: outcome.TaskProtocolSupported, Checks: outcome.Checks,
		TriggeredBy: request.Subject, TestedAt: now,
	}); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if err = auditModelEvent(r.Context(), tx, request, "model_connection.created", connectionID, map[string]any{
		"baseURL": connection.BaseURL, "modelID": connection.ModelID,
		"contextWindow": map[string]any{"value": value, "source": source, "providerReportedMax": outcome.ProviderContextMax},
		"enabled":       connection.Enabled, "admissionState": connection.AdmissionState,
		"authRevision": connection.CredentialRevision, "testId": connection.LastTestID.UUID.String(),
	}); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: h.connectionView(r, &connection), RequestId: request.RequestID})
}

func (h *ModelConnectionAdminHandlers) update(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", "")
		return
	}
	tx, ok := TransactionFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusInternalServerError, "INTERNAL", "model connection transaction is unavailable", request.RequestID)
		return
	}
	connectionID, ok := modelConnectionPathID(w, r, request, "")
	if !ok {
		return
	}
	body, ok := decodeModelBody(w, r, "connectionUpsertRequest", request)
	if !ok {
		return
	}
	if body.ExpectedRevision == nil || *body.ExpectedRevision < 1 {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "expectedRevision is required", request.RequestID)
		return
	}
	if err := validateModelConnectionInput(body); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	existing, err := modelconnection.Get(r.Context(), tx, request.TenantID, connectionID)
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if existing.Revision != *body.ExpectedRevision {
		writeModelError(w, http.StatusConflict, "CONFLICT", "配置已变化，请关闭后重新打开编辑。", request.RequestID)
		return
	}
	configChanged := existing.BaseURL != strings.TrimSpace(body.BaseURL) ||
		existing.ModelID != strings.TrimSpace(body.ModelID) ||
		contextDiffers(existing.ContextValue, body.ContextWindow) ||
		body.Credential.Action == "replace"
	if body.Credential.Action != "keep" && body.Credential.Action != "replace" {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "请选择已配置凭据或输入新的 API Key。", request.RequestID)
		return
	}
	enabled := existing.Enabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	if !existing.Enabled && enabled && existing.ConnectionState != "passed" && !configChanged {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "请先测试连接，通过后才能启用。", request.RequestID)
		return
	}
	var outcome modelconnection.ProbeOutcome
	if configChanged {
		apiKey := body.Credential.APIKey
		if body.Credential.Action == "keep" {
			// Keeping the credential must never clear it; a changed
			// configuration re-tests with the stored envelope opened.
			opened, openErr := h.sealer.Open(r.Context(), request.TenantID, connectionID, existing.CredentialEnvelope)
			if openErr != nil {
				writeModelServiceError(w, r, openErr)
				return
			}
			apiKey = string(opened)
		}
		outcome = modelconnection.Probe(r.Context(), body.BaseURL, body.ModelID, apiKey, body.ContextWindow)
		if outcome.State != "passed" {
			writeTestFailed(w, request, outcome)
			return
		}
	}
	now := time.Now()
	updated := existing
	updated.BaseURL = strings.TrimSpace(body.BaseURL)
	updated.ModelID = strings.TrimSpace(body.ModelID)
	if configChanged {
		value, source, adoptErr := adoptContext(body.ContextWindow, outcome.ProviderContextMax)
		if adoptErr != nil {
			writeModelServiceError(w, r, adoptErr)
			return
		}
		updated.ContextValue, updated.ContextSource, updated.ProviderReportedMax = value, source, outcome.ProviderContextMax
		updated.ConnectionState, updated.ConnectionCheckedAt, updated.ConnectionFailureCode = outcome.State, &now, nil
		if body.Credential.Action == "replace" {
			envelope, sealErr := h.sealer.Seal(r.Context(), request.TenantID, connectionID, []byte(body.Credential.APIKey))
			if sealErr != nil {
				writeModelServiceError(w, r, sealErr)
				return
			}
			updated.CredentialEnvelope = envelope
			updated.CredentialRevision = existing.CredentialRevision + 1
		}
		updated.LastTestID = uuid.NullUUID{UUID: uuid.Must(uuid.NewV7()), Valid: true}
	}
	updated.Enabled = enabled
	updated.UpdatedBy = request.Subject
	updated.EvaluateAdmission(h.admission(), now)
	if err = modelconnection.Update(r.Context(), tx, updated, *body.ExpectedRevision); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	// The stored row carries the bumped revision and clock; re-read it so the
	// response reports the persisted state instead of the in-memory draft.
	if updated, err = modelconnection.Get(r.Context(), tx, request.TenantID, connectionID); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if updated.LastTestID != existing.LastTestID {
		if err = modelconnection.InsertTest(r.Context(), tx, modelconnection.TestReceipt{
			TenantID: request.TenantID, TestID: updated.LastTestID.UUID, ConnectionID: connectionID,
			State: outcome.State, TaskProtocolSupported: outcome.TaskProtocolSupported, Checks: outcome.Checks,
			TriggeredBy: request.Subject, TestedAt: now,
		}); err != nil {
			writeModelServiceError(w, r, err)
			return
		}
	}
	if err = auditModelEvent(r.Context(), tx, request, "model_connection.updated", connectionID, map[string]any{
		"baseURL": updated.BaseURL, "modelID": updated.ModelID, "enabled": updated.Enabled,
		"enabledBefore": existing.Enabled, "admissionState": updated.AdmissionState,
		"authReplaced": body.Credential.Action == "replace", "authRevision": updated.CredentialRevision,
	}); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: h.connectionView(r, &updated), RequestId: request.RequestID})
}

func (h *ModelConnectionAdminHandlers) test(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", "")
		return
	}
	tx, ok := TransactionFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusInternalServerError, "INTERNAL", "model connection transaction is unavailable", request.RequestID)
		return
	}
	connectionID, ok := modelConnectionPathID(w, r, request, ":test")
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxIdempotentRequestBody+1))
	var body struct {
		ExpectedRevision int64 `json:"expectedRevision"`
	}
	if err != nil || contract.Validate(modelConnectionContract+"connectionTestRequest", raw) != nil ||
		json.Unmarshal(raw, &body) != nil || body.ExpectedRevision < 1 {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "连接测试请求不合法", request.RequestID)
		return
	}
	existing, err := modelconnection.Get(r.Context(), tx, request.TenantID, connectionID)
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if existing.Revision != body.ExpectedRevision {
		writeModelError(w, http.StatusConflict, "CONFLICT", "配置已变化，请关闭后重新打开编辑。", request.RequestID)
		return
	}
	apiKeyBytes, err := h.sealer.Open(r.Context(), request.TenantID, connectionID, existing.CredentialEnvelope)
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	// The re-test observes the stored configuration only; it never changes
	// enabled and never rewrites admission material.
	outcome := modelconnection.Probe(r.Context(), existing.BaseURL, existing.ModelID, string(apiKeyBytes), existing.ContextValue)
	now := time.Now()
	receipt := modelconnection.TestReceipt{
		TenantID: request.TenantID, TestID: uuid.Must(uuid.NewV7()), ConnectionID: connectionID,
		State: outcome.State, TaskProtocolSupported: outcome.TaskProtocolSupported, Checks: outcome.Checks,
		FailureCode: outcome.FailureCode, TriggeredBy: request.Subject, TestedAt: now,
	}
	if err = modelconnection.InsertTest(r.Context(), tx, receipt); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	var contextValue *int
	contextSource := existing.ContextSource
	if outcome.ProviderContextMax != nil && (existing.ContextValue == nil || existing.ContextSource == "provider_reported") {
		contextValue, contextSource = outcome.ProviderContextMax, "provider_reported"
	}
	if err = modelconnection.RecordTestResult(r.Context(), tx, request.TenantID, connectionID,
		outcome.State, now, outcome.FailureCode, receipt.TestID, contextValue, contextSource, outcome.ProviderContextMax); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	if err = auditModelEvent(r.Context(), tx, request, "model_connection.tested", connectionID, map[string]any{
		"state": outcome.State, "failureCode": outcome.FailureCode, "testId": receipt.TestID.String(),
	}); err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: testView(receipt), RequestId: request.RequestID})
}

func (h *ModelConnectionAdminHandlers) getTest(w http.ResponseWriter, r *http.Request) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeModelError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", "")
		return
	}
	testID, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, adminModelConnectionTestsPath+"/"))
	if err != nil {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "test identifier is invalid", request.RequestID)
		return
	}
	var receipt modelconnection.TestReceipt
	err = persistence.WithTenantTx(r.Context(), h.pool, request.TenantID, func(tx pgx.Tx) error {
		var err error
		receipt, err = modelconnection.GetTest(r.Context(), tx, request.TenantID, testID)
		return err
	})
	if err != nil {
		writeModelServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: testView(receipt), RequestId: request.RequestID})
}

func modelConnectionPathID(w http.ResponseWriter, r *http.Request, request auth.RequestContext, suffix string) (uuid.UUID, bool) {
	value := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, adminModelConnectionsPath+"/"), suffix)
	id, err := uuid.Parse(value)
	if err != nil {
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "connection identifier is invalid", request.RequestID)
		return uuid.Nil, false
	}
	return id, true
}

func validateModelConnectionInput(body modelConnectionUpsertBody) error {
	if err := modelconnection.ValidateRoute(body.BaseURL, body.ModelID); err != nil {
		return err
	}
	return modelconnection.ValidateContextWindow(body.ContextWindow)
}

func contextDiffers(stored *int, requested *int) bool {
	if stored == nil || requested == nil {
		return stored != requested
	}
	return *stored != *requested
}

// adoptContext resolves the stored context window: a provider measurement is
// adopted automatically, a manual value is kept as an explicit tightening, and
// an unmeasurable service requires an explicit value instead of a guess.
func adoptContext(requested *int, measured *int) (*int, string, error) {
	if requested != nil {
		return requested, "administrator_entered", nil
	}
	if measured != nil {
		return measured, "provider_reported", nil
	}
	return nil, "", modelconnection.ErrContextRequired
}

// writeTestFailed reports a failed real test without persisting anything; the
// receipt-shaped details let the form show exactly which check failed.
func writeTestFailed(w http.ResponseWriter, request auth.RequestContext, outcome modelconnection.ProbeOutcome) {
	details := map[string]interface{}{
		"connectionState": outcome.State,
		"failureCode":     outcome.FailureCode,
		"checks":          outcome.Checks,
	}
	writeJSON(w, http.StatusConflict, api.ErrorEnvelope{
		Code: "CONFLICT", Message: "测试未通过，尚未保存本次配置。", RequestId: request.RequestID, Retryable: false, Details: &details,
	})
}

func auditModelEvent(ctx context.Context, tx pgx.Tx, request auth.RequestContext, eventType string, connectionID uuid.UUID, payload map[string]any) error {
	_, err := audit.Append(ctx, tx, audit.Entry{
		TenantID: request.TenantID, RecordID: uuid.Must(uuid.NewV7()), EventType: eventType,
		EntityKind: "model_connection", EntityID: connectionID, Subject: request.Subject, Payload: payload,
	})
	return err
}

func writeModelServiceError(w http.ResponseWriter, r *http.Request, err error) {
	request, _ := auth.RequestContextFromContext(r.Context())
	var database *pgconn.PgError
	switch {
	case errors.Is(err, modelconnection.ErrInvalidInput):
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error(), request.RequestID)
	case errors.Is(err, modelconnection.ErrContextRequired):
		writeModelError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "服务未报告上下文长度，无法自动识别，请填写后重试。", request.RequestID)
	case errors.Is(err, modelconnection.ErrRevisionConflict):
		writeModelError(w, http.StatusConflict, "CONFLICT", "配置已变化，请关闭后重新打开编辑。", request.RequestID)
	case errors.Is(err, modelconnection.ErrDuplicateConnection):
		writeModelError(w, http.StatusConflict, "CONFLICT", "已存在相同服务地址与模型 ID 的模型连接。", request.RequestID)
	case errors.Is(err, modelconnection.ErrNotFound):
		writeModelError(w, http.StatusNotFound, "NOT_FOUND", "模型连接不存在。", request.RequestID)
	case errors.Is(err, modelconnection.ErrSealedCredential):
		writeModelError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "模型凭据后端不可用，请先配置受控加密后端。", request.RequestID)
	case errors.As(err, &database):
		switch database.Code {
		case "42501", "28000":
			writeModelError(w, http.StatusForbidden, "FORBIDDEN", "model connection operation was rejected", request.RequestID)
		default:
			writeModelError(w, http.StatusInternalServerError, "INTERNAL", "模型连接操作失败。", request.RequestID)
		}
	default:
		writeModelError(w, http.StatusInternalServerError, "INTERNAL", "模型连接操作失败。", request.RequestID)
	}
}

func writeModelError(w http.ResponseWriter, status int, code, message, requestID string) {
	if requestID == "" {
		requestID = uuid.Must(uuid.NewV7()).String()
	}
	writeJSON(w, status, api.ErrorEnvelope{Code: api.ErrorEnvelopeCode(code), Message: message, RequestId: requestID, Retryable: status >= 500})
}
