package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"ops-platform/internal/integrations/kubernetes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/egress"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/deepflow"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/persistence"
	"ops-platform/internal/source"
)

func NewSourceConnectionService(pool persistence.TxBeginner, account string) (*source.ConnectionService, error) {
	allowed, err := egress.AllowedCIDRs(os.Getenv("SOURCE_ALLOWED_CIDRS"))
	if err != nil {
		return nil, err
	}
	ports, err := egress.AllowedPorts(os.Getenv("SOURCE_ALLOWED_PORTS"))
	if err != nil {
		return nil, err
	}
	sealer, err := sourceCredentialSealerFromEnv(account)
	if err != nil {
		return nil, err
	}
	return &source.ConnectionService{Pool: pool, Sealer: sealer, Allowed: allowed, AllowedPort: ports}, nil
}
func sourceCredentialSealerFromEnv(account string) (modelconnection.CredentialSealer, error) {
	key := os.Getenv("OPENBAO_SOURCE_TRANSIT_KEY")
	if key != "" {
		if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(key) {
			return nil, errors.New("source credential key invalid")
		}
		for _, reserved := range []string{os.Getenv("OPENBAO_MFA_TRANSIT_KEY"), os.Getenv("OPENBAO_MODEL_TRANSIT_KEY"), os.Getenv("OPENBAO_NOTIFICATION_TRANSIT_KEY"), "evidence-archive", "audit-signing", "investigation-signing"} {
			if key == reserved {
				return nil, errors.New("source credential key must be dedicated")
			}
		}
	}
	return dedicatedCredentialSealerFromEnv("OPENBAO_SOURCE_TRANSIT_KEY", account)
}

type managedSourceLoader struct {
	service         *source.ConnectionService
	dir             string
	qualified       map[string]*kubernetes.Client
	activeMaterials map[string]bool
}

func newManagedSourceLoader(pool persistence.TxBeginner) (*managedSourceLoader, error) {
	service, err := NewSourceConnectionService(pool, "ops-worker")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(os.Getenv("SOURCE_MATERIAL_DIRECTORY"), "ops-managed-sources-")
	if err != nil {
		return nil, err
	}
	return &managedSourceLoader{service: service, dir: dir, qualified: map[string]*kubernetes.Client{}, activeMaterials: map[string]bool{}}, nil
}
func (l *managedSourceLoader) Close() {
	for _, client := range l.qualified {
		client.CloseIdleConnections()
	}
	_ = os.RemoveAll(l.dir)
}
func (l *managedSourceLoader) write(id uuid.UUID, name string, body []byte) (string, error) {
	dir := filepath.Join(l.dir, id.String())
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(body) {
		return path, nil
	}
	if err := os.WriteFile(path+".next", body, 0600); err != nil {
		return "", err
	}
	if err := os.Rename(path+".next", path); err != nil {
		return "", err
	}
	return path, nil
}

// Every reload reconstructs dynamic sources from current tenant rows, never
// from prior decrypted state. Disabled, rotated-away or broadened scopes stop.
func (l *managedSourceLoader) Apply(ctx context.Context, c *SP04Config) error {
	type item struct {
		registration source.SourceRegistration
		material     source.ConnectionMaterial
		err          error
	}
	rows, err := l.service.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rows.Rollback(ctx)
	tenantRows, err := rows.Query(ctx, `SELECT tenant_id FROM platform.tenants WHERE status='active' ORDER BY tenant_id`)
	if err != nil {
		return err
	}
	var tenants []uuid.UUID
	for tenantRows.Next() {
		var id uuid.UUID
		if err := tenantRows.Scan(&id); err != nil {
			tenantRows.Close()
			return err
		}
		tenants = append(tenants, id)
	}
	err = tenantRows.Err()
	tenantRows.Close()
	if err != nil {
		return err
	}
	if err = rows.Commit(ctx); err != nil {
		return err
	}
	var items []item
	for _, tenant := range tenants {
		err := persistence.WithTenantTx(ctx, l.service.Pool, tenant, func(tx pgx.Tx) error {
			registrations, err := source.RegistrationsTx(ctx, tx, tenant)
			if err != nil {
				return err
			}
			for _, r := range registrations {
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform.source_connection_materials WHERE tenant_id=$1 AND source_id=$2)`, tenant, r.SourceID).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					continue
				}
				entry := item{registration: r}
				if r.Status == "active" {
					entry.material, entry.err = l.service.ReadCurrent(ctx, tx, r)
				}
				items = append(items, entry)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	owned := map[string]bool{}
	for _, item := range items {
		owned[item.registration.TenantID.String()+"|"+item.registration.SourceID.String()] = true
	}
	clusters := []SP04Cluster{}
	sources := []SP04Source{}
	for _, item := range c.Clusters {
		if !owned[item.Tenant+"|"+item.SourceID] {
			clusters = append(clusters, item)
		}
	}
	for _, item := range c.Sources {
		if !owned[item.Binding.Tenant+"|"+item.Binding.SourceID] {
			sources = append(sources, item)
		}
	}
	for _, entry := range items {
		r, m := entry.registration, entry.material
		if r.Status != "active" {
			continue
		}
		if entry.err != nil || !withinRuntimeScope(m.Scope, r.DataScopeMapping) {
			if err := recordSourceCredentialObservation(ctx, l.service.Pool, r.TenantID, r.SourceID, r.Revision, r.CredentialRevision, r.AuthRef, evidence.Digest(nil), "unavailable", "managed_material_unavailable"); err != nil {
				return err
			}
			continue
		}
		ca := m.Input.CAPEM
		if ca == "" && r.SourceType == "kubernetes" {
			if err := recordSourceCredentialObservation(ctx, l.service.Pool, r.TenantID, r.SourceID, r.Revision, r.CredentialRevision, r.AuthRef, evidence.Digest(nil), "unavailable", "managed_material_unavailable"); err != nil {
				return err
			}
			continue
		}
		caFile := ""
		if ca != "" {
			caFile, err = l.write(m.MaterialID, "ca.pem", []byte(ca))
			if err != nil {
				return err
			}
		}
		if r.SourceType == "kubernetes" {
			token, err := l.write(m.MaterialID, "token", []byte(m.Input.Token))
			if err != nil {
				return err
			}
			cluster := SP04Cluster{Managed: true, Tenant: r.TenantID.String(), ClusterUID: r.ClusterUID, SourceID: r.SourceID.String(), SourceRevision: r.Revision, BackendLogicalID: r.BackendLogicalID, AuthRef: r.AuthRef, CredentialRevision: r.CredentialRevision, Endpoint: m.Input.Endpoint, CAFile: caFile, TokenFile: token, LeaseNamespace: m.Input.LeaseNamespace, LeaseName: m.Input.LeaseName, Namespaces: r.DataScopeMapping.Scopes["namespace"]}
			// A new or changed source must pass its own complete read-only
			// check before it can trigger a shared runtime replacement.
			cacheKey := fmt.Sprintf("%s/%d", m.MaterialID, r.Revision)
			client := l.qualified[cacheKey]
			if client == nil {
				client, err = clusterClient(cluster)
				if err != nil {
					l.discardCandidate(m.MaterialID)
					continue
				}
				binding := evidence.Binding{Tenant: r.TenantID.String(), SourceID: r.SourceID.String(), Revision: r.Revision, SourceType: r.SourceType, BackendLogicalID: r.BackendLogicalID, Endpoint: m.Input.Endpoint, ScopeMapping: r.DataScopeMapping}
				bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
				err = qualifyClusterClient(bounded, l.service.Pool, client, cluster, binding, []string{cluster.LeaseName})
				cancel()
				if err != nil {
					client.CloseIdleConnections()
					l.discardCandidate(m.MaterialID)
					continue
				}
				l.qualified[cacheKey] = client
			} else if err = client.CheckCredential(ctx); err != nil {
				client.CloseIdleConnections()
				delete(l.qualified, cacheKey)
				l.discardCandidate(m.MaterialID)
				continue
			}
			clusters = append(clusters, cluster)
		} else {
			raw, err := managedHTTPMaterial(r, m)
			if err != nil {
				return err
			}
			file, err := l.write(m.MaterialID, "credential.json", raw)
			if err != nil {
				return err
			}
			configured := SP04Source{Managed: true, Name: r.SourceType, AuthRef: r.AuthRef, CredentialRevision: r.CredentialRevision, CredentialFile: file, CAFile: caFile, Mode: "live", Binding: evidence.Binding{Tenant: r.TenantID.String(), SourceID: r.SourceID.String(), Revision: r.Revision, SourceType: r.SourceType, BackendLogicalID: r.BackendLogicalID, Endpoint: m.Input.Endpoint, ScopeMapping: r.DataScopeMapping}}
			if r.SourceType == "deepflow" {
				configured.DeepFlowLive = &deepflow.LiveConfig{ControllerEndpoint: m.Input.ControllerEndpoint, DomainLCUUID: m.Input.DomainID, ClusterUID: r.ClusterUID}
			}
			sources = append(sources, configured)
		}
	}
	readySources := sources[:0]
	for _, item := range sources {
		if item.Managed && item.Name == "deepflow" {
			ready := false
			for _, cluster := range clusters {
				if cluster.Tenant == item.Binding.Tenant && cluster.ClusterUID == item.DeepFlowLive.ClusterUID {
					ready = true
					break
				}
			}
			if !ready {
				continue
			}
		}
		readySources = append(readySources, item)
	}
	c.Clusters, c.Sources = clusters, readySources
	return nil
}

type managedCredentialTransport struct {
	base http.RoundTripper
	file string
}

func (t managedCredentialTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, err := readCredentialFile(t.file)
	if err != nil {
		return nil, err
	}
	credential, err := decodeSourceCredential(raw)
	if err != nil || r.URL.Scheme != "https" {
		return nil, errors.New("managed source credential unavailable")
	}
	copy := r.Clone(r.Context())
	copy.Header = r.Header.Clone()
	switch credential.Mode {
	case "basic":
		if credential.Username == "" || credential.Password == "" {
			return nil, errors.New("managed source credential unavailable")
		}
		copy.SetBasicAuth(credential.Username, credential.Password)
	case "bearer":
		if credential.Token == "" || strings.ContainsAny(credential.Token, " \t\r\n") {
			return nil, errors.New("managed source credential unavailable")
		}
		copy.Header.Set("Authorization", "Bearer "+credential.Token)
	default:
		return nil, errors.New("managed source credential unavailable")
	}
	return t.base.RoundTrip(copy)
}

func (l *managedSourceLoader) Prune(c *SP04Config) {
	active := map[string]bool{}
	keep := func(path string) {
		relative, err := filepath.Rel(l.dir, path)
		if err == nil && !strings.HasPrefix(relative, "..") {
			active[strings.Split(relative, string(os.PathSeparator))[0]] = true
		}
	}
	for _, cluster := range c.Clusters {
		if cluster.Managed {
			keep(cluster.TokenFile)
		}
	}
	for _, item := range c.Sources {
		if item.Managed {
			keep(item.CredentialFile)
		}
	}
	l.activeMaterials = active
	for key, client := range l.qualified {
		material := strings.Split(key, "/")[0]
		keep := false
		for _, cluster := range c.Clusters {
			if cluster.Managed && fmt.Sprintf("%s/%d", material, cluster.SourceRevision) == key && strings.Contains(cluster.TokenFile, material) {
				keep = true
				break
			}
		}
		if !keep {
			client.CloseIdleConnections()
			delete(l.qualified, key)
		}
	}
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !active[entry.Name()] {
			_ = os.RemoveAll(filepath.Join(l.dir, entry.Name()))
		}
	}
}

func (l *managedSourceLoader) discardCandidate(id uuid.UUID) {
	if !l.activeMaterials[id.String()] {
		_ = os.RemoveAll(filepath.Join(l.dir, id.String()))
	}
}

func managedHTTPMaterial(r source.SourceRegistration, m source.ConnectionMaterial) ([]byte, error) {
	return json.Marshal(sourceCredentialEnvelope{SchemaVersion: "ops-source-http-credentials/v2", BindingNonce: m.BindingNonce, Mode: m.Input.Mode, Username: m.Input.Username, Password: m.Input.Password, Token: m.Input.Token, AuthRef: r.AuthRef, CredentialRevision: r.CredentialRevision})
}
