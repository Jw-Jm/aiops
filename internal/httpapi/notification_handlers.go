package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"ops-platform/gen/api"
	"ops-platform/internal/auth"
	"ops-platform/internal/notification"
	"ops-platform/internal/persistence"
)

const adminNotificationsPath = "/api/v1/admin"
const adminSilencesPath = "/api/v1/admin/silences"
const adminRuleLinksPath = "/api/v1/admin/alert-rule-links"
const adminSuppressionsPath = "/api/v1/admin/notification-suppressions"

// NotificationAdminHandlers serves the notification channel, route, delivery,
// silence and alert-rule-link routes. Writes require the native step-up bound
// to the exact request body; endpoints are secrets and are never echoed.
type NotificationAdminHandlers struct {
	service *notification.Service
	pool    persistence.TxBeginner
	createChannelH,
	updateChannelH,
	testChannelH,
	createRouteH,
	retryDeliveryH,
	createSilenceH,
	updateSilenceH,
	endSilenceH,
	createRuleLinkH,
	updateRuleLinkH http.Handler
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
	h.createSilenceH = role(newTenantAdminStepUpIdempotency(pool, "create-notification-silence")(http.HandlerFunc(h.createSilence)))
	h.updateSilenceH = role(newTenantAdminStepUpIdempotency(pool, "update-notification-silence")(http.HandlerFunc(h.updateSilence)))
	h.endSilenceH = role(newTenantAdminStepUpIdempotency(pool, "end-notification-silence")(http.HandlerFunc(h.endSilence)))
	h.createRuleLinkH = role(newTenantAdminStepUpIdempotency(pool, "create-notification-rule-link")(http.HandlerFunc(h.createRuleLink)))
	h.updateRuleLinkH = role(newTenantAdminStepUpIdempotency(pool, "update-notification-rule-link")(http.HandlerFunc(h.updateRuleLink)))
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
	case path == adminSilencesPath && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listSilences)).ServeHTTP(w, r)
	case path == adminSilencesPath && method == http.MethodPost:
		h.createSilenceH.ServeHTTP(w, r)
	case strings.HasPrefix(path, adminSilencesPath+"/") && strings.HasSuffix(path, ":end") && method == http.MethodPost:
		h.endSilenceH.ServeHTTP(w, r)
	case strings.HasPrefix(path, adminSilencesPath+"/") && method == http.MethodPatch:
		h.updateSilenceH.ServeHTTP(w, r)
	case path == adminRuleLinksPath && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listRuleLinks)).ServeHTTP(w, r)
	case path == adminRuleLinksPath && method == http.MethodPost:
		h.createRuleLinkH.ServeHTTP(w, r)
	case strings.HasPrefix(path, adminRuleLinksPath+"/") && method == http.MethodPatch:
		h.updateRuleLinkH.ServeHTTP(w, r)
	case path == adminSuppressionsPath && method == http.MethodGet:
		auth.RequireRole(auth.PlatformAdmin)(http.HandlerFunc(h.listSuppressions)).ServeHTTP(w, r)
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

func silenceJSON(silence notification.Silence) map[string]any {
	var canonical any
	if silence.ResourceCanonicalID != nil {
		canonical = *silence.ResourceCanonicalID
	}
	var endedAt any
	if silence.EndedAt != nil {
		endedAt = *silence.EndedAt
	}
	return map[string]any{"tenantId": silence.TenantID, "silenceId": silence.SilenceID, "name": silence.Name, "clusterUid": silence.ClusterUID,
		"namespace": silence.Namespace, "resourceCanonicalId": canonical, "startsAt": silence.StartsAt, "endsAt": silence.EndsAt,
		"reason": silence.Reason, "status": silence.Status, "endedAt": endedAt, "revision": silence.Revision,
		"createdAt": silence.CreatedAt, "updatedAt": silence.UpdatedAt}
}

func ruleLinkJSON(link notification.RuleLink) map[string]any {
	var canonical any
	if link.ResourceCanonicalID != nil {
		canonical = *link.ResourceCanonicalID
	}
	return map[string]any{"tenantId": link.TenantID, "ruleLinkId": link.RuleLinkID, "name": link.Name, "matchMode": link.MatchMode,
		"ruleIdentity": link.RuleIdentity, "clusterUid": link.ClusterUID, "namespace": link.Namespace,
		"resourceCanonicalId": canonical, "status": link.Status, "revision": link.Revision,
		"createdAt": link.CreatedAt, "updatedAt": link.UpdatedAt}
}

func suppressionJSON(suppression notification.Suppression) map[string]any {
	var silenceID, ruleLinkID any
	if suppression.SilenceID != nil {
		silenceID = *suppression.SilenceID
	}
	if suppression.RuleLinkID != nil {
		ruleLinkID = *suppression.RuleLinkID
	}
	return map[string]any{"tenantId": suppression.TenantID, "suppressionId": suppression.SuppressionID, "silenceId": silenceID,
		"ruleLinkId": ruleLinkID, "incidentId": suppression.IncidentID, "routeId": suppression.RouteID, "decidedAt": suppression.DecidedAt}
}

func parseOptionalUUIDQuery(r *http.Request, w http.ResponseWriter, names ...string) (map[string]*uuid.UUID, bool) {
	values := map[string]*uuid.UUID{}
	for _, name := range names {
		raw := r.URL.Query().Get(name)
		if raw == "" {
			continue
		}
		parsed, err := uuid.Parse(raw)
		if err != nil {
			request, _ := auth.RequestContextFromContext(r.Context())
			writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", name+" is invalid", request.RequestID)
			return nil, false
		}
		values[name] = &parsed
	}
	return values, true
}

func (h *NotificationAdminHandlers) listSilences(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	silences, err := h.service.ListSilences(r.Context(), request)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(silences))
	for _, silence := range silences {
		data = append(data, silenceJSON(silence))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) createSilence(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Name                string `json:"name"`
		ClusterUID          string `json:"clusterUid"`
		Namespace           string `json:"namespace"`
		ResourceCanonicalID string `json:"resourceCanonicalId"`
		StartsAt            string `json:"startsAt"`
		EndsAt              string `json:"endsAt"`
		Reason              string `json:"reason"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	startsAt, startErr := time.Parse(time.RFC3339Nano, body.StartsAt)
	endsAt, endErr := time.Parse(time.RFC3339Nano, body.EndsAt)
	if startErr != nil || endErr != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "silence window times must be RFC3339 instants", request.RequestID)
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	silence, err := service.CreateSilence(r.Context(), request, notification.SilenceInput{Name: body.Name, ClusterUID: body.ClusterUID, Namespace: body.Namespace, ResourceCanonicalID: body.ResourceCanonicalID, StartsAt: startsAt, EndsAt: endsAt, Reason: body.Reason})
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: silenceJSON(silence), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) updateSilence(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	silenceID, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, adminSilencesPath+"/"))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "silence identifier is invalid", request.RequestID)
		return
	}
	var body struct {
		ExpectedRevision int64   `json:"expectedRevision"`
		EndsAt           *string `json:"endsAt"`
		Reason           *string `json:"reason"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	var endsAt *time.Time
	if body.EndsAt != nil {
		parsed, parseErr := time.Parse(time.RFC3339Nano, *body.EndsAt)
		if parseErr != nil {
			writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "silence window times must be RFC3339 instants", request.RequestID)
			return
		}
		endsAt = &parsed
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	silence, err := service.UpdateSilence(r.Context(), request, silenceID, body.ExpectedRevision, endsAt, body.Reason)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: silenceJSON(silence), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) endSilence(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	silenceID, err := uuid.Parse(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, adminSilencesPath+"/"), ":end"))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "silence identifier is invalid", request.RequestID)
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expectedRevision"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	silence, err := service.EndSilence(r.Context(), request, silenceID, body.ExpectedRevision)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: silenceJSON(silence), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) listRuleLinks(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	links, err := h.service.ListRuleLinks(r.Context(), request)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(links))
	for _, link := range links {
		data = append(data, ruleLinkJSON(link))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) createRuleLink(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Name                string `json:"name"`
		MatchMode           string `json:"matchMode"`
		RuleIdentity        string `json:"ruleIdentity"`
		ClusterUID          string `json:"clusterUid"`
		Namespace           string `json:"namespace"`
		ResourceCanonicalID string `json:"resourceCanonicalId"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	link, err := service.CreateRuleLink(r.Context(), request, notification.RuleLinkInput{Name: body.Name, MatchMode: body.MatchMode, RuleIdentity: body.RuleIdentity, ClusterUID: body.ClusterUID, Namespace: body.Namespace, ResourceCanonicalID: body.ResourceCanonicalID})
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusCreated, api.SuccessEnvelope{Data: ruleLinkJSON(link), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) updateRuleLink(w http.ResponseWriter, r *http.Request) {
	request, ok := h.actor(w, r)
	if !ok {
		return
	}
	ruleLinkID, err := uuid.Parse(strings.TrimPrefix(r.URL.Path, adminRuleLinksPath+"/"))
	if err != nil {
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "rule link identifier is invalid", request.RequestID)
		return
	}
	var body struct {
		ExpectedRevision int64  `json:"expectedRevision"`
		Status           string `json:"status"`
	}
	if !decodeNotificationBody(w, r, &body, request) {
		return
	}
	service, ok := h.writeService(w, r, request.RequestID)
	if !ok {
		return
	}
	link, err := service.UpdateRuleLink(r.Context(), request, ruleLinkID, body.ExpectedRevision, body.Status)
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	writeJSON(w, http.StatusOK, api.SuccessEnvelope{Data: ruleLinkJSON(link), RequestId: request.RequestID})
}

func (h *NotificationAdminHandlers) listSuppressions(w http.ResponseWriter, r *http.Request) {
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
	filters, ok := parseOptionalUUIDQuery(r, w, "incidentId", "silenceId", "ruleLinkId")
	if !ok {
		return
	}
	suppressions, err := h.service.ListSuppressions(r.Context(), request, limit, filters["incidentId"], filters["silenceId"], filters["ruleLinkId"])
	if err != nil {
		writeNotificationServiceError(w, err, request.RequestID)
		return
	}
	data := make([]any, 0, len(suppressions))
	for _, suppression := range suppressions {
		data = append(data, suppressionJSON(suppression))
	}
	writeJSON(w, http.StatusOK, api.PageEnvelope{Data: data, Meta: api.PageEnvelope_Meta{}, RequestId: request.RequestID})
}

func writeNotificationServiceError(w http.ResponseWriter, err error, requestID string) {
	var silenced *notification.ErrSilenced
	switch {
	case errors.As(err, &silenced):
		writeNotificationError(w, http.StatusConflict, "SILENCE_ACTIVE", "delivery is currently suppressed by "+silenced.Reference, requestID)
	case errors.Is(err, notification.ErrInvalidInput):
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "notification input is invalid", requestID)
	case errors.Is(err, notification.ErrUnknownScope):
		writeNotificationError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "notification scope names a cluster unknown to this tenant", requestID)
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
