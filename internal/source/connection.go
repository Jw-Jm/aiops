package source

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/audit"
	"ops-platform/internal/auth"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/egress"
	"ops-platform/internal/evidence"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/persistence"
)

var ErrMaterialUnavailable = errors.New("source connection material unavailable")
var ErrCollectorConflict = errors.New("another active collector owns this cluster")
var ErrConnectionDenied = errors.New("source authentication or authorization denied")
var ErrConnectionUnavailable = errors.New("source temporarily unavailable")
var ErrClusterMismatch = errors.New("source cluster identity mismatch")
var ErrEndpointMissing = errors.New("source endpoint not found")
var ErrConnectionRejected = errors.New("source connection verification failed")

// Secrets are accepted only on writes; only ConnectionView is returned publicly.
type ConnectionInput struct {
	ControllerEndpoint string `json:"controllerEndpoint"`
	DomainID           string `json:"domainId"`
	ExpectedRevision   int64  `json:"expectedRevision"`
	Endpoint           string `json:"endpoint"`
	CAPEM              string `json:"caPem"`
	Mode               string `json:"mode"`
	Username           string `json:"username"`
	Password           string `json:"password"`
	Token              string `json:"token"`
	LeaseNamespace     string `json:"leaseNamespace"`
	LeaseName          string `json:"leaseName"`
}
type ConnectionView struct {
	Endpoint           string `json:"endpoint"`
	Mode               string `json:"mode"`
	CredentialRevision int64  `json:"credentialRevision"`
	Configured         bool   `json:"configured"`
}
type ConnectionMaterial struct {
	BindingNonce       string           `json:"bindingNonce"`
	Input              ConnectionInput  `json:"connection"`
	TenantID           uuid.UUID        `json:"tenantId"`
	SourceID           uuid.UUID        `json:"sourceId"`
	MaterialID         uuid.UUID        `json:"materialId"`
	AuthRef            string           `json:"authRef"`
	CredentialRevision int64            `json:"credentialRevision"`
	Scope              DataScopeMapping `json:"scope"`
}
type ConnectionService struct {
	Pool        persistence.TxBeginner
	Sealer      modelconnection.CredentialSealer
	Allowed     func(string) bool
	AllowedPort func(string) bool
}

func (in ConnectionInput) Validate(kind string) error {
	u, err := url.Parse(in.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || in.ExpectedRevision < 1 || len(in.Endpoint) > 2048 || len(in.CAPEM) > 64<<10 {
		return ErrInvalidInput
	}
	if kind != "kubernetes" && kind != "victoriametrics" && kind != "victorialogs" && kind != "redfish" && kind != "deepflow" {
		return ErrScopeIncompatible
	}
	if in.CAPEM != "" {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(in.CAPEM)) {
			return ErrInvalidInput
		}
	}
	if in.Mode == "basic" {
		if (kind != "victoriametrics" && kind != "victorialogs" && kind != "redfish") || !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`).MatchString(in.Username) || (len(in.Password) < 1 || len(in.Password) > 1024 || strings.ContainsAny(in.Password, "\r\n")) || in.Token != "" {
			return ErrInvalidInput
		}
	} else if in.Mode == "bearer" {
		if in.Token == "" || len(in.Token) > 32<<10 || strings.ContainsAny(in.Token, " \t\r\n") || in.Password != "" || in.Username != "" {
			return ErrInvalidInput
		}
	} else {
		return ErrInvalidInput
	}
	if kind == "redfish" && in.Mode != "basic" {
		return ErrInvalidInput
	}
	if kind == "kubernetes" && in.CAPEM == "" {
		return ErrInvalidInput
	}
	if kind == "deepflow" {
		controller, err := url.Parse(in.ControllerEndpoint)
		if err != nil || controller.Scheme != "https" || controller.Hostname() == "" || controller.User != nil || controller.RawQuery != "" || controller.Fragment != "" || controller.Path != "" || len(in.ControllerEndpoint) > 2048 || in.Mode != "bearer" {
			return ErrInvalidInput
		}
		if _, err = uuid.Parse(in.DomainID); err != nil {
			return ErrInvalidInput
		}
	} else if in.ControllerEndpoint != "" || in.DomainID != "" {
		return ErrInvalidInput
	}
	if kind == "kubernetes" {
		dns := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
		if in.Mode != "bearer" || strings.Count(in.Token, ".") != 2 || !dns.MatchString(in.LeaseNamespace) || len(in.LeaseNamespace) > 63 || !dns.MatchString(in.LeaseName) || len(in.LeaseName) > 63 {
			return ErrInvalidInput
		}
	} else if in.LeaseNamespace != "" || in.LeaseName != "" {
		return ErrInvalidInput
	}
	return nil
}
func (s *ConnectionService) Client(in ConnectionInput) (*http.Client, error) {
	if s == nil || s.Allowed == nil {
		return nil, ErrMaterialUnavailable
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if in.CAPEM != "" {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(in.CAPEM)) {
			return nil, ErrInvalidInput
		}
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	}
	return egress.GuardClient(&http.Client{Transport: transport, Timeout: 8 * time.Second}, s.Allowed, s.AllowedPort)
}

// Probe is bounded and read-only. It proves reachability and cluster identity;
// Worker qualification separately proves the complete declared read-only scope.
func (s *ConnectionService) Probe(ctx context.Context, in ConnectionInput, registration SourceRegistration) error {
	client, err := s.Client(in)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	endpoint := in.Endpoint
	path := "/api/v1/query?query=vector(1)"
	switch registration.SourceType {
	case "kubernetes":
		path = "/api/v1/namespaces/kube-system"
	case "victorialogs":
		// The impossible UID avoids reading an unscoped log record during
		// connectivity testing; actual scoped data is qualified by Worker.
		path = "/select/logsql/query?query=" + url.QueryEscape(`{uid="__ops_connection_probe_no_resource__"}`) + "&limit=1"
	case "redfish":
		path = "/redfish/v1/"
	case "deepflow":
		endpoint = in.ControllerEndpoint
		path = "/v1/info/" + in.DomainID + "/"
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+path, nil)
	if err != nil {
		return ErrInvalidInput
	}
	if in.Mode == "basic" {
		r.SetBasicAuth(in.Username, in.Password)
	} else {
		r.Header.Set("Authorization", "Bearer "+in.Token)
	}
	if registration.SourceType == "deepflow" {
		if len(registration.DataScopeMapping.Scopes["organization"]) != 1 {
			return ErrScopeIncompatible
		}
		r.Header.Set("X-Org-Id", registration.DataScopeMapping.Scopes["organization"][0])
	}
	response, err := client.Do(r)
	if err != nil {
		if errors.Is(err, egress.ErrDenied) {
			return egress.ErrDenied
		}
		return fmt.Errorf("%w: %w", ErrConnectionRejected, ErrConnectionUnavailable)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return fmt.Errorf("%w: %w", ErrConnectionRejected, ErrConnectionDenied)
	}
	if response.StatusCode == 404 {
		return fmt.Errorf("%w: %w", ErrConnectionRejected, ErrEndpointMissing)
	}
	if response.StatusCode >= 500 {
		return fmt.Errorf("%w: %w", ErrConnectionRejected, ErrConnectionUnavailable)
	}
	if err != nil || len(body) > 1<<20 || response.StatusCode != 200 {
		return ErrConnectionRejected
	}
	if registration.SourceType == "kubernetes" {
		var identity struct {
			Metadata struct {
				UID string `json:"uid"`
			} `json:"metadata"`
		}
		if json.Unmarshal(body, &identity) != nil || identity.Metadata.UID != registration.ClusterUID {
			return fmt.Errorf("%w: %w", ErrConnectionRejected, ErrClusterMismatch)
		}
	}
	return nil
}
func (s *ConnectionService) Save(ctx context.Context, tx pgx.Tx, actor auth.RequestContext, id uuid.UUID, in ConnectionInput) (SourceRegistration, error) {
	if err := authorizeAdmin(ctx, tx, actor); err != nil {
		return SourceRegistration{}, err
	}
	current, err := loadSource(ctx, tx, actor.TenantID, id, true)
	if err != nil {
		return current, err
	}
	if current.Revision != in.ExpectedRevision {
		return current, ErrRevisionConflict
	}
	if current.SourceType == "kubernetes" && !slices.Contains(current.DataScopeMapping.Scopes["namespace"], in.LeaseNamespace) {
		return current, ErrScopeIncompatible
	}
	if err = in.Validate(current.SourceType); err != nil {
		return current, err
	}
	cluster, err := loadCluster(ctx, tx, actor.TenantID, current.ClusterID, true)
	if err != nil {
		return current, err
	}
	if cluster.Status != "active" {
		return current, ErrScopeIncompatible
	}
	if current.ClusterUID == "" || !current.ScopeSupported() {
		return current, ErrScopeIncompatible
	}
	if s == nil || s.Sealer == nil {
		return current, ErrMaterialUnavailable
	}
	if _, missing := s.Sealer.(modelconnection.UnavailableSealer); missing {
		return current, ErrMaterialUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err = s.Probe(bounded, in, current); err != nil {
		return current, err
	}
	if current.SourceType == "redfish" && (current.DataScopeMapping.NativeTenant != "" || len(current.DataScopeMapping.RequiredLabels) > 0 || len(current.DataScopeMapping.Scopes) != 1 || len(current.DataScopeMapping.Scopes["cluster"]) != 1) {
		return current, ErrScopeIncompatible
	}
	if current.SourceType == "deepflow" {
		var ready bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.source_registrations s JOIN LATERAL(SELECT state,valid_until FROM platform.source_permission_checks p WHERE p.tenant_id=s.tenant_id AND p.source_id=s.source_id AND p.source_revision=s.revision AND p.credential_revision=s.credential_revision ORDER BY p.checked_at DESC,p.check_id DESC LIMIT 1)p ON true WHERE s.tenant_id=$1 AND s.cluster_id=$2 AND s.source_type='kubernetes' AND s.status='active' AND p.state='passed' AND p.valid_until>clock_timestamp())`, actor.TenantID, current.ClusterID).Scan(&ready); err != nil {
			return current, err
		}
		if !ready {
			return current, ErrScopeIncompatible
		}
	}
	if current.SourceType == "deepflow" && (len(current.DataScopeMapping.Scopes["organization"]) != 1 || len(current.DataScopeMapping.Scopes["namespace"]) == 0) {
		return current, ErrScopeIncompatible
	}
	// One source per cluster owns the graph lease; duplicate collector identities
	// cannot silently replace an active deployment-pinned source.
	if current.SourceType == "kubernetes" && current.Status == "active" {
		if err := checkCollectorActivation(ctx, tx, actor.TenantID, id, current.ClusterID, true); err != nil {
			return current, err
		}
	}
	material := ConnectionMaterial{Input: in, TenantID: actor.TenantID, SourceID: id, MaterialID: uuid.New(), AuthRef: current.AuthRef, CredentialRevision: current.CredentialRevision + 1, Scope: current.DataScopeMapping}
	nonce := make([]byte, 32)
	if _, err = rand.Read(nonce); err != nil {
		return current, ErrMaterialUnavailable
	}
	material.BindingNonce = base64.RawStdEncoding.EncodeToString(nonce)
	plain, err := json.Marshal(material)
	if err != nil {
		return current, err
	}
	envelope, err := s.Sealer.Seal(bounded, actor.TenantID, material.MaterialID, plain)
	if err != nil {
		return current, ErrMaterialUnavailable
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return current, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO platform.source_connection_materials(tenant_id,source_id,material_id,credential_revision,auth_ref,endpoint,mode,envelope,source_scope,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, actor.TenantID, id, material.MaterialID, material.CredentialRevision, current.AuthRef, in.Endpoint, in.Mode, raw, current.DataScopeMapping, actor.Subject); err != nil {
		return current, err
	}
	if _, err = tx.Exec(ctx, `UPDATE platform.source_registrations SET credential_revision=$1,revision=revision+1,updated_at=clock_timestamp() WHERE tenant_id=$2 AND source_id=$3`, material.CredentialRevision, actor.TenantID, id); err != nil {
		return current, err
	}
	updated, err := loadSource(ctx, tx, actor.TenantID, id, false)
	if err != nil {
		return updated, err
	}
	if err = appendSourceRevision(ctx, tx, updated, actor.Subject); err != nil {
		return updated, err
	}
	_, err = audit.Append(ctx, tx, audit.Entry{TenantID: actor.TenantID, RecordID: uuid.New(), EntityKind: "source_registration", EntityID: id, Subject: actor.Subject, EventType: "source_registration.connection_saved", Payload: map[string]any{"revision": updated.Revision, "auth_version": updated.CredentialRevision, "material_id": material.MaterialID}})
	updated.Connection = &ConnectionView{Endpoint: in.Endpoint, Mode: in.Mode, CredentialRevision: updated.CredentialRevision, Configured: true}
	return updated, err
}

// ReadCurrent only returns material bound to the current registration version.
func (s *ConnectionService) ReadCurrent(ctx context.Context, tx pgx.Tx, registration SourceRegistration) (ConnectionMaterial, error) {
	var object uuid.UUID
	var envelope platformcrypto.Envelope
	var raw []byte
	if s == nil || s.Sealer == nil {
		return ConnectionMaterial{}, ErrMaterialUnavailable
	}
	if err := tx.QueryRow(ctx, `SELECT m.material_id,m.envelope FROM platform.source_connection_materials m JOIN platform.source_registrations s USING(tenant_id,source_id,credential_revision,auth_ref) WHERE m.tenant_id=$1 AND m.source_id=$2 AND m.credential_revision=$3 AND m.auth_ref=$4 AND s.revision=$5 AND s.status='active'`, registration.TenantID, registration.SourceID, registration.CredentialRevision, registration.AuthRef, registration.Revision).Scan(&object, &raw); err != nil {
		return ConnectionMaterial{}, err
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return ConnectionMaterial{}, ErrMaterialUnavailable
	}
	plain, err := s.Sealer.Open(ctx, registration.TenantID, object, envelope)
	if err != nil {
		return ConnectionMaterial{}, ErrMaterialUnavailable
	}
	var material ConnectionMaterial
	if json.Unmarshal(plain, &material) != nil || len(material.BindingNonce) != 43 || material.TenantID != registration.TenantID || material.SourceID != registration.SourceID || material.MaterialID != object || material.AuthRef != registration.AuthRef || material.CredentialRevision != registration.CredentialRevision || material.Input.Validate(registration.SourceType) != nil {
		return material, ErrMaterialUnavailable
	}
	return material, nil
}

// RegistrationsTx is shared by the dynamic worker and the tenant admin views.
func RegistrationsTx(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]SourceRegistration, error) {
	return listSources(ctx, tx, tenant)
}
func attachConnections(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, items []SourceRegistration) error {
	rows, err := tx.Query(ctx, `SELECT m.source_id,m.endpoint,m.mode,m.credential_revision FROM platform.source_connection_materials m JOIN platform.source_registrations s USING(tenant_id,source_id,credential_revision,auth_ref) WHERE m.tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var view ConnectionView
		view.Configured = true
		if err := rows.Scan(&id, &view.Endpoint, &view.Mode, &view.CredentialRevision); err != nil {
			return err
		}
		for i := range items {
			if items[i].SourceID == id {
				copy := view
				items[i].Connection = &copy
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for i := range items {
		r := &items[i]
		if r.Connection == nil || r.Status != "active" {
			continue
		}
		binding := evidence.Binding{Tenant: r.TenantID.String(), SourceID: r.SourceID.String(), Revision: r.Revision, SourceType: r.SourceType, BackendLogicalID: r.BackendLogicalID, Endpoint: r.Connection.Endpoint, ScopeMapping: r.DataScopeMapping}
		raw, _ := json.Marshal(binding)
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.adapter_scope_verifications v JOIN platform.source_registrations s USING(tenant_id,source_id) JOIN platform.cluster_registrations c USING(tenant_id,cluster_id) WHERE v.tenant_id=$1 AND v.source_id=$2 AND v.source_revision=$3 AND v.binding_digest=$4 AND v.adapter_version=$5 AND v.expires_at>clock_timestamp() AND s.status='active' AND c.status='active')`, tenant, r.SourceID, r.Revision, evidence.Digest(raw), "sp04/"+r.SourceType+"/v1").Scan(&verified); err != nil {
			return err
		}
		if verified {
			r.QueryCapability = map[string]string{"state": "enabled", "verification": "verified", "reason": "current_adapter_isolation_verified"}
		}
	}
	return nil
}

// Serialize all activation paths, including historical rollback and new
// registrations, against material saves on this cluster.
func checkCollectorActivation(ctx context.Context, tx pgx.Tx, tenant, id, cluster uuid.UUID, materialSave bool) error {
	if cluster == uuid.Nil {
		return nil
	}
	if _, err := loadCluster(ctx, tx, tenant, cluster, true); err != nil {
		return err
	}
	var collision bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.source_registrations s WHERE s.tenant_id=$1 AND s.cluster_id=$2 AND s.source_type='kubernetes' AND s.source_id<>$3 AND s.status='active' AND ($4 OR EXISTS(SELECT 1 FROM platform.source_connection_materials m WHERE m.tenant_id=s.tenant_id AND m.source_id=s.source_id) OR EXISTS(SELECT 1 FROM platform.source_connection_materials m WHERE m.tenant_id=$1 AND m.source_id=$3)))`, tenant, cluster, id, materialSave).Scan(&collision)
	if err != nil {
		return err
	}
	if collision {
		return ErrCollectorConflict
	}
	return nil
}
