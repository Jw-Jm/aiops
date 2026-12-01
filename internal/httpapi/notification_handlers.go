package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"ops-platform/gen/api"
	"ops-platform/internal/auth"
	"ops-platform/internal/notification"
	"ops-platform/internal/persistence"
)

const adminNotificationsPath = "/api/v1/admin"

// NotificationAdminHandlers serves the notification channel, route and
// delivery routes. Writes require the native step-up bound to the exact
// request body; endpoints are secrets and are never echoed.
type NotificationAdminHandlers struct {
	service *notification.Service
	pool    persistence.TxBeginner
	createChannelH,
	updateChannelH,
	testChannelH,
	createRouteH,
	retryDeliveryH http.Handler
}

// A nil service keeps the routes mounted but fail closed: deployments that
// have not resolved a sealer and egress policy never serve notification
// mutations, and existing Foundation callers keep constructing normally.
func NewNotificationAdminRouter(service *notification.Service, pool persistence.TxBeginner) (*NotificationAdminHandlers, error) {
	if pool == nil {
		return nil, errors.New("notification idempotency pool is required")
	}
	h := &NotificationAdminHandlers{service: service, pool: pool}
	role := auth.RequireRole(auth.PlatformAdmin)
	h.createChannelH = role(newTenantAdminStepUpIdempotency(pool, "create-notification-channel")(http.HandlerFunc(h.createChannel)))
	h.updateChannelH = role(newTenantAdminStepUpIdempotency(pool, "update-notification-channel")(http.HandlerFunc(h.updateChannel)))
	h.testChannelH = role(notificationExecutionBoundary(pool, "test-notification-channel")(http.HandlerFunc(h.testChannel)))
	h.createRouteH = role(newTenantAdminStepUpIdempotency(pool, "create-notification-route")(http.HandlerFunc(h.createRoute)))
	h.retryDeliveryH = role(notificationExecutionBoundary(pool, "retry-notification-delivery")(http.HandlerFunc(h.retryDelivery)))
	return h, nil
}

func (h *NotificationAdminHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.service == nil {
		request, _ := auth.RequestContextFromContext(r.Context())
		writeNotificationError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "notification administration is not configured in this deployment", request.RequestID)
		return
	}
	path, method := r.URL.Path, r.Method
	switch {
	case path == adminNotificationsPath+"/notification-channels" && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listChannels)).ServeHTTP(w, r)
	case path == adminNotificationsPath+"/notification-channels" && method == http.MethodPost:
		h.createChannelH.ServeHTTP(w, r)
	case strings.HasPrefix(path, adminNotificationsPath+"/notification-channels/") && method == http.MethodPatch:
		h.updateChannelH.ServeHTTP(w, r)
	case strings.HasPrefix(path, adminNotificationsPath+"/notification-channels/") && strings.HasSuffix(path, ":test") && method == http.MethodPost:
		h.testChannelH.ServeHTTP(w, r)
	case path == adminNotificationsPath+"/notification-routes" && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listRoutes)).ServeHTTP(w, r)
	case path == adminNotificationsPath+"/notification-routes" && method == http.MethodPost:
		h.createRouteH.ServeHTTP(w, r)
	case path == adminNotificationsPath+"/notification-deliveries" && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listDeliveries)).ServeHTTP(w, r)
	case strings.HasPrefix(path, adminNotificationsPath+"/notification-deliveries/") && strings.HasSuffix(path, ":retry") && method == http.MethodPost:
		h.retryDeliveryH.ServeHTTP(w, r)
	default:
		request, _ := auth.RequestContextFromContext(r.Context())
		writeNotificationError(w, http.StatusNotFound, "NOT_FOUND", "endpoint is unavailable", request.RequestID)
	}
}

func (h *NotificationAdminHandlers) actor(w http.ResponseWriter, r *http.Request) (auth.RequestContext, bool) {
	request, ok := auth.RequestContextFromContext(r.Context())
	if !ok {
		writeNotificationError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "a verified request context is required", request.RequestID)
		return request, false
	}
	return request, true
}

func decodeNotificationBody(w http.ResponseWriter, r *http.Request, target any, request auth.RequestContext) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxIdempotentRequestBody+1))
	if err != nil || len(raw) > maxIdempotentRequestBody {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "request body is invalid", request.RequestID)
		return false
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "request body is invalid", request.RequestID)
		return false
	}
	return true
}

func (h *NotificationAdminHandlers) listChannels(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	channels, err := h.service.ListChannels(r.Context(), request)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(channels))
	for _, channel := range channels {
		data = append(data, channelJSON(channel))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func channelJSON(channel notification.Channel) map[string]any {
	return map[string]any{"tenantId": channel.TenantID, "channelId": channel.ChannelID, "name": channel.Name, "kind": channel.Kind,
		"endpointDigest": channel.EndpointDigest, "status": channel.Status, "revision": channel.Revision, "createdAt": channel.CreatedAt, "updatedAt": channel.UpdatedAt}
}

func routeJSON(route notification.Route) map[string]any {
	return map[string]any{"tenantId": route.TenantID, "routeId": route.RouteID, "serviceId": route.ServiceID, "channelId": route.ChannelID,
		"severity": route.Severity, "status": route.Status, "revision": route.Revision, "createdAt": route.CreatedAt, "updatedAt": route.UpdatedAt}
}

func deliveryJSON(delivery notification.Delivery) map[string]any {
	var routeID, serviceID, incidentID any
	if delivery.RouteID != nil {
		routeID = delivery.RouteID
	}
	if delivery.ServiceID != nil {
		serviceID = delivery.ServiceID
	}
	if delivery.IncidentID != nil {
		incidentID = delivery.IncidentID
	}
	var responseStatus any
	if delivery.ResponseStatus != nil {
		responseStatus = *delivery.ResponseStatus
	}
	return map[string]any{"tenantId": delivery.TenantID, "deliveryId": delivery.DeliveryID, "channelId": delivery.ChannelID,
		"routeId": routeID, "serviceId": serviceID, "incidentId": incidentID, "kind": delivery.Kind, "state": delivery.State,
		"attempt": delivery.Attempt, "responseStatus": responseStatus, "responseSummary": delivery.ResponseSummary,
		"dispatchedAt": delivery.DispatchedAt, "recordedAt": delivery.RecordedAt}
}

func (h *NotificationAdminHandlers) createChannel(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Name     string `json:"name"`
		Endpoint string `json:"endpoint"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	channel, err := service.CreateChannel(r.Context(), request, body.Name, body.Endpoint)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: channelJSON(channel), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) updateChannel(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	channelID, err := uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, adminNotificationsPath+"/notification-channels/"), ""))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "channel identifier is invalid", request.RequestID)
		return
	}
	var body struct {
		ExpectedRevision int64   `json:"expectedRevision"`
		Status           *string `json:"status"`
		Endpoint         *string `json:"endpoint"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	channel, err := service.UpdateChannel(r.Context(), request, channelID, body.ExpectedRevision, body.Status, body.Endpoint)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: channelJSON(channel), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) testChannel(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	raw := strings.TrimPrefix(r.URL.Path, adminNotificationsPath+"/notification-channels/")
	channelID, err := uuid.Parse(strings.TrimSuffix(raw, ":test"))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "channel identifier is invalid", request.RequestID)
		return
	}
	delivery, err := h.service.ControlledTest(r.Context(), request, channelID)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: deliveryJSON(delivery), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) listRoutes(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	routes, err := h.service.ListRoutes(r.Context(), request)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(routes))
	for _, route := range routes {
		data = append(data, routeJSON(route))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) createRoute(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		ServiceID string   `json:"serviceId"`
		ChannelID string   `json:"channelId"`
		Severity  []string `json:"severity"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	serviceID, serviceErr := uuid.Parse(body.ServiceID)
	channelID, channelErr := uuid.Parse(body.ChannelID)
	if serviceErr != nil || channelErr != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "notification route is invalid", request.RequestID)
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	route, err := service.CreateRoute(r.Context(), request, serviceID, channelID, body.Severity)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: routeJSON(route), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) listDeliveries(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 200 {
			writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "limit is invalid", request.RequestID)
			return
		}
		limit = parsed
	}
	deliveries, err := h.service.ListDeliveries(r.Context(), request, limit)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(deliveries))
	for _, delivery := range deliveries {
		data = append(data, deliveryJSON(delivery))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) retryDelivery(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	raw := strings.TrimPrefix(r.URL.Path, adminNotificationsPath+"/notification-deliveries/")
	deliveryID, err := uuid.Parse(strings.TrimSuffix(raw, ":retry"))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "delivery identifier is invalid", request.RequestID)
		return
	}
	delivery, err := h.service.Retry(r.Context(), request, deliveryID)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: deliveryJSON(delivery), RequestId: request.RequestID})
}

func writeNotificationServiceError(w http.ResponseWriter, err error, requestID string) {
	switch {
	case errors.Is(err, notification.ErrInvalidInput):
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "notification input is invalid", requestID)
	case errors.Is(err, notification.ErrConflict):
		writeNotificationError(w, http.StatusConflict, "CONFLICT", "notification revision or identity conflicts with current state", requestID)
	case errors.Is(err, notification.ErrNotFound):
		writeNotificationError(w, http.StatusNotFound, "NOT_FOUND", "notification channel, route or delivery was not found", requestID)
	default:
		writeNotificationError(w, http.StatusInternalServerError, "INTERNAL", "notification request failed", requestID)
	}
}

func writeNotificationError(w http.ResponseWriter, status int, code, message, requestID string) {
	if requestID == "" {
		requestID = uuid.Must(uuid.NewV7()).String()
	}
	writeJSON(w, status, api.ErrorEnvelope{Code: api.ErrorEnvelopeCode(code), Message: message, RequestId: requestID})
}

func (h *NotificationAdminHandlers) writeService(w http.ResponseWriter, r *http.Request, requestID string) (*notification.Service, bool) {
	tx, ok := TransactionFromContext(r.Context())
	if !ok {
		writeNotificationError(w, 500, "INTERNAL", "notification write transaction unavailable", requestID)
		return nil, false
	}
	return h.service.InTransaction(tx), true
}
