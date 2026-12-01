package app

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"k8s.io/apimachinery/pkg/util/validation"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"ops-platform/internal/action"
	"ops-platform/internal/analytics"
	"ops-platform/internal/auth"
	"ops-platform/internal/contract"
	"ops-platform/internal/egress"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/integrations/deepflow"
	"ops-platform/internal/integrations/k8sgpt"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/integrations/redfish"
	"ops-platform/internal/observability"
	"ops-platform/internal/resourcestore"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type SP04Cluster struct {
	Managed                                                                                                bool   `json:",omitempty"`
	AuthRef                                                                                                string `json:",omitempty"`
	CredentialRevision                                                                                     int64  `json:",omitempty"`
	DedicatedCollector                                                                                     bool   `json:",omitempty"`
	SourceScopeDigest                                                                                      string `json:"-"`
	Tenant, ClusterUID, SourceID, BackendLogicalID, Endpoint, CAFile, TokenFile, LeaseNamespace, LeaseName string
	// Namespaces is the exact namespace scope of the registered source. It is
	// validated against the registration before any list/watch is issued, so a
	// declaration cannot silently become an all-namespaces collection.
	// ClusterWatch uses a single list/watch per kind with the validated namespace allowlist.
	ClusterWatch   bool
	PodLogs        bool
	Namespaces     []string
	SourceRevision int64
	QPS            int
	Burst          int
}
type SP04Source struct {
	Managed                bool   `json:",omitempty"`
	AuthRef                string `json:",omitempty"`
	CredentialRevision     int64  `json:",omitempty"`
	AnalysisQualifications []analytics.Qualification
	Name                   string
	Binding                evidence.Binding
	CAFile                 string
	CredentialFile         string
	ScopeProbe             *evidence.Query
	Mode                   string
	FrozenEndpoints        []deepflow.Endpoint
	DeepFlowLive           *deepflow.LiveConfig
	L7Context              bool
	L7ScopeProbe           *evidence.Query
}
type SP04Config struct {
	LeaseNames                                                                                                                                                                  []string
	IdentityMode                                                                                                                                                                string
	SP05                                                                                                                                                                        *SP05Config
	ListenAddress, OwnerEndpoint, ServerName, CertificateFile, PrivateKeyFile, CAFile, CRLFile, Namespace, ContextPrivateKeyFile, ContextPublicKeyFile, ArchiveBackendLogicalID string
	AllowedWorkerCIDRs                                                                                                                                                          []string
	Clusters                                                                                                                                                                    []SP04Cluster
	Sources                                                                                                                                                                     []SP04Source
}

func loadSP04() (*SP04Config, error) {
	return loadSP04File(os.Getenv("SP04_RUNTIME_FILE"), os.Getenv("SP04_OWNER_ENDPOINT"))
}

func loadSP04File(path, ownerOverride string) (*SP04Config, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 256<<10 {
		return nil, errors.New("SP04 runtime configuration unavailable")
	}
	var c SP04Config
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || c.Namespace == "" || c.CAFile == "" || c.CRLFile == "" || c.CertificateFile == "" || c.PrivateKeyFile == "" || c.ServerName == "" {
		return nil, errors.New("SP04 runtime configuration invalid")
	}
	if !validIdentityMode(c.IdentityMode) {
		return nil, errors.New("SP04 workload identity mode invalid")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return nil, errors.New("SP04 runtime configuration has trailing payload")
	}
	if c.SP05 != nil {
		if c.SP05.Analyzer.Enabled && (!c.SP05.Enabled || c.SP05.Analyzer.SHA256 != k8sgpt.NativeLockedBinarySHA256() || (c.SP05.Analyzer.Architecture != "" && c.SP05.Analyzer.SHA256 != k8sgpt.LockedBinaryForArchitecture(c.SP05.Analyzer.Architecture))) {
			return nil, errors.New("SP05 Analyzer requires an enabled phase and admitted binary SHA256")
		}
		seen := map[string]bool{}
		for _, b := range c.SP05.IngestionBindings {
			if _, err := uuid.Parse(b.Tenant); err != nil {
				return nil, errors.New("SP05 tenant binding invalid")
			}
			if _, err := uuid.Parse(b.SourceID); err != nil || b.Subject == "" || b.RegistrationRevision < 1 || b.CredentialRevision < 1 || seen[b.Tenant+"|"+b.Subject] {
				return nil, errors.New("SP05 source binding invalid")
			}
			seen[b.Tenant+"|"+b.Subject] = true
		}
	}
	if ownerOverride != "" {
		c.OwnerEndpoint = ownerOverride
	}
	return &c, nil
}

type fileCRL struct{ path string }

func (f fileCRL) CurrentWorkloadCRL() (*x509.RevocationList, time.Time) {
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return nil, time.Time{}
	}
	if b, _ := pem.Decode(raw); b != nil {
		raw = b.Bytes
	}
	crl, err := x509.ParseRevocationList(raw)
	if err != nil {
		return nil, time.Time{}
	}
	stat, err := os.Stat(f.path)
	if err != nil {
		return nil, time.Time{}
	}
	return crl, stat.ModTime()
}
func (c *SP04Config) tls(ctx context.Context, server bool) (*tls.Config, auth.WorkloadTrust, error) {
	if !validIdentityMode(c.IdentityMode) {
		return nil, auth.WorkloadTrust{}, errors.New("SP04 workload identity mode invalid")
	}
	if c.IdentityMode == "openbao-kubernetes" {
		local, peer := "ops-api", "ops-worker"
		if server {
			local, peer = peer, local
		}
		identity, err := auth.NewWorkloadIdentity(c.Namespace, peer)
		if err != nil {
			return nil, auth.WorkloadTrust{}, err
		}
		config, trust, err := runtimeWorkloadIdentity(ctx, c.Namespace, local, c.CAFile, []auth.WorkloadIdentity{identity})
		if err != nil || server {
			return config, trust, err
		}
		config.ClientAuth = tls.NoClientCert
		config.RootCAs, config.ServerName = trust.Roots, c.ServerName
		config.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return graph.ErrScope
			}
			_, err := auth.VerifyWorkload(auth.WithWorkloadTrust(ctx, trust), state.PeerCertificates[0])
			return err
		}
		return config, trust, nil
	}
	raw, err := os.ReadFile(c.CAFile)
	if err != nil {
		return nil, auth.WorkloadTrust{}, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return nil, auth.WorkloadTrust{}, errors.New("SP04 CA invalid")
	}
	cert, err := tls.LoadX509KeyPair(c.CertificateFile, c.PrivateKeyFile)
	if err != nil {
		return nil, auth.WorkloadTrust{}, err
	}
	apiID, err := auth.NewWorkloadIdentity(c.Namespace, "ops-api")
	if err != nil {
		return nil, auth.WorkloadTrust{}, err
	}
	workerID, err := auth.NewWorkloadIdentity(c.Namespace, "ops-worker")
	if err != nil {
		return nil, auth.WorkloadTrust{}, err
	}
	trust := auth.WorkloadTrust{Roots: roots, Allowed: []auth.WorkloadIdentity{apiID, workerID}, CRLSource: fileCRL{c.CRLFile}}
	if server {
		trust.Allowed = []auth.WorkloadIdentity{apiID}
		config, err := auth.WorkloadMTLSServerConfig(ctx, trust)
		if err != nil {
			return nil, trust, err
		}
		config.Certificates = []tls.Certificate{cert}
		return config, trust, nil
	}
	peerTrust := trust
	peerTrust.Allowed = []auth.WorkloadIdentity{workerID}
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{cert}, ServerName: c.ServerName, VerifyConnection: func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return graph.ErrScope
		}
		_, err := auth.VerifyWorkload(auth.WithWorkloadTrust(ctx, peerTrust), state.PeerCertificates[0])
		return err
	}}, trust, nil
}
func (c *SP04Config) endpointAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return false
	}
	for _, allowed := range c.AllowedWorkerCIDRs {
		_, network, err := net.ParseCIDR(allowed)
		if err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

// Audit verification targets the configured namespace's Worker service.
// Graph ownership routes retain their separate Pod CIDR allowlist.
func (c *SP04Config) auditEndpointAllowed(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil &&
		u.Host == "ops-worker."+c.Namespace+".svc.cluster.local:8082" &&
		u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}
func NewSP04API(ctx context.Context, pool *pgxpool.Pool) (*httpapi.SP04Handlers, error) {
	h := &httpapi.SP04Handlers{Pool: pool, SP05: &httpapi.SP05Handlers{Pool: pool}}
	c, err := loadSP04()
	if err != nil || c == nil {
		return h, err
	}
	if c.SP05 != nil {
		h.SP05.Enabled = c.SP05.Enabled
		h.SP05.Bindings = c.SP05.IngestionBindings
	}
	config, _, err := c.tls(ctx, false)
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(c.ContextPrivateKeyFile)
	if err != nil || len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("SP04 scope signing key invalid")
	}
	h.SigningKey = key
	h.Client = &http.Client{Transport: newWorkloadTransport(config), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	h.EndpointAllowed = c.endpointAllowed
	h.AuditEndpoint = "https://ops-worker." + c.Namespace + ".svc.cluster.local:8082"
	h.AuditEndpointAllowed = c.auditEndpointAllowed
	return h, nil
}

type tokenTransport struct {
	base http.RoundTripper
	file string
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, err := os.ReadFile(t.file)
	if err != nil {
		return nil, errors.New("source credential unavailable")
	}
	copy := r.Clone(r.Context())
	copy.Header = r.Header.Clone()
	copy.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(raw)))
	return t.base.RoundTrip(copy)
}

var nativeClusterRateBudgets sync.Map

func clusterClient(c SP04Cluster) (*kubernetes.Client, error) {
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil || endpoint.Scheme != "https" {
		return nil, errors.New("Kubernetes collection requires HTTPS")
	}
	raw, err := os.ReadFile(c.CAFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return nil, errors.New("Kubernetes CA invalid")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}
	qps, burst := c.QPS, c.Burst
	if qps == 0 {
		qps = 10
	}
	if burst == 0 {
		burst = 25
	}
	if qps > 10 || burst > 25 {
		return nil, errors.New("SP04 two-worker cluster budget requires QPS<=10 and burst<=25 per worker")
	}
	budget, err := kubernetes.NewRateBudget(qps, burst)
	if err != nil {
		return nil, err
	}
	shared, _ := nativeClusterRateBudgets.LoadOrStore(c.ClusterUID, budget)
	pacing := shared.(*kubernetes.RateBudget)
	var dataTransport http.RoundTripper = transport
	if c.Managed {
		allowed, err := egress.AllowedCIDRs(os.Getenv("SOURCE_ALLOWED_CIDRS"))
		if err != nil {
			return nil, err
		}
		ports, err := egress.AllowedPorts(os.Getenv("SOURCE_ALLOWED_PORTS"))
		if err != nil {
			return nil, err
		}
		guarded, err := egress.GuardClient(&http.Client{Transport: transport}, allowed, ports)
		if err != nil {
			return nil, err
		}
		dataTransport = guarded.Transport
	}
	credential := func(context.Context) (string, error) { return readProjectedToken(c.TokenFile) }
	if c.DedicatedCollector {
		if !validNamespaceName(c.LeaseNamespace) {
			return nil, errors.New("collector identity namespace invalid")
		}
		issuer, err := action.NewKubernetesREST(c.Endpoint, c.CAFile, c.TokenFile)
		if err != nil {
			return nil, err
		}
		issuer.Client.Transport = collectorIssuerTransport{base: issuer.Client.Transport, budget: pacing}
		credential = newCollectorCredential(issuer, c.LeaseNamespace).Token
		dataTransport = collectorDataTransport{base: transport, issuer: issuer.Client}
	}
	client, err := kubernetes.NewClient(c.Endpoint, &http.Client{Transport: dataTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, qps, burst)
	if err != nil {
		return nil, err
	}
	if err = client.ShareRateBudget(pacing); err != nil {
		return nil, err
	}
	if err = client.SetBearerCredential(credential); err != nil {
		return nil, err
	}

	return client, nil
}

// validateCollectorScope makes the collection path identical to the registered
// source scope before the first request: the declared namespaces must equal the
// registered namespace scope, the registration must not declare a native tenant
// (Kubernetes collection has no implementation for it), the Graph Lease must be
// inside that scope, and every required resource must have a known native
// scope. A drift here is a configuration error, never an implicit broadcast.
func validateCollectorScope(cluster SP04Cluster, binding evidence.Binding) error {
	if binding.Tenant != cluster.Tenant || binding.SourceID != cluster.SourceID || binding.Revision != cluster.SourceRevision ||
		binding.SourceType != "kubernetes" || binding.BackendLogicalID != cluster.BackendLogicalID {
		return errors.New("Kubernetes collection binding does not match its configuration")
	}
	if binding.ScopeMapping.NativeTenant != "" {
		return errors.New("Kubernetes collection does not support a native tenant data scope")
	}
	if len(binding.ScopeMapping.Scopes["cluster"]) != 1 || binding.ScopeMapping.Scopes["cluster"][0] != cluster.ClusterUID {
		return errors.New("Kubernetes collection cluster scope does not match its identity")
	}
	for dimension := range binding.ScopeMapping.Scopes {
		if dimension != "cluster" && dimension != "namespace" {
			return errors.New("unsupported Kubernetes collection scope dimension")
		}
	}
	registered := map[string]bool{}
	for _, namespace := range binding.ScopeMapping.Scopes["namespace"] {
		if !validNamespaceName(namespace) || registered[namespace] {
			return errors.New("registered Kubernetes source namespace scope is invalid")
		}
		registered[namespace] = true
	}
	if len(registered) == 0 {
		return errors.New("registered Kubernetes source has no namespace scope")
	}
	declared := map[string]bool{}
	for _, namespace := range cluster.Namespaces {
		if !validNamespaceName(namespace) || declared[namespace] {
			return errors.New("Kubernetes collection namespace configuration is invalid")
		}
		if !registered[namespace] {
			return errors.New("Kubernetes collection namespace exceeds the registered source scope")
		}
		declared[namespace] = true
	}
	if len(declared) == 0 {
		return errors.New("Kubernetes collection requires an explicit namespace scope")
	}
	if len(declared) != len(registered) {
		return errors.New("Kubernetes collection does not cover the registered source namespace scope")
	}
	if !declared[cluster.LeaseNamespace] {
		return errors.New("Graph Lease namespace is outside the Kubernetes collection scope")
	}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		if !gvr.Collected() {
			return errors.New("unclassified Kubernetes collection resource: " + gvr.Key())
		}
	}
	return nil
}

func validNamespaceName(value string) bool {
	return value != "" && len(value) <= 63 && len(validation.IsDNS1123Label(value)) == 0
}
func startSP04Worker(ctx context.Context, pool *pgxpool.Pool, archive *evidence.ArchiveService, runtime *observability.Runtime, c *SP04Config, auditVerifier ...AuditRangeVerifier) (func(), error) {
	if c.ListenAddress == "" || !c.endpointAllowed(c.OwnerEndpoint) || c.ArchiveBackendLogicalID == "" {
		return nil, errors.New("SP04 Worker listener/route/archive identity invalid")
	}
	runContext, cancel := context.WithCancel(ctx)
	var group sync.WaitGroup
	handlers := map[string]graph.InternalHandler{}
	qualifiedClients := map[string]*kubernetes.Client{}
	initialized := false
	clients := []func(){}
	closeClients := func() {
		for _, close := range clients {
			close()
		}
	}
	defer func() {
		if !initialized {
			cancel()
			group.Wait()
			closeClients()
		}
	}()
	key, err := os.ReadFile(c.ContextPublicKeyFile)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("SP04 context verification key invalid")
	}
	tlsConfig, trust, err := c.tls(runContext, true)
	if err != nil {
		return nil, err
	}
	seenSources := map[string]bool{}
	for _, source := range c.Sources {
		if _, err := uuid.Parse(source.Binding.SourceID); err != nil || seenSources[source.Binding.SourceID] || (source.Binding.SourceType != "" && source.Name != source.Binding.SourceType) {
			return nil, errors.New("source IDs must be unique and Adapter type must match registration")
		}
		seenSources[source.Binding.SourceID] = true
	}
	if pool == nil || archive == nil || archive.Pool == nil {
		return nil, errors.New("SP04 database and archive service required")
	}
	if archive.BackendLogicalID == "" {
		archive.BackendLogicalID = c.ArchiveBackendLogicalID
	}
	if archive.BackendLogicalID != c.ArchiveBackendLogicalID {
		return nil, errors.New("SP04 archive backend identity changed")
	}
	for _, cluster := range c.Clusters {
		if _, err := uuid.Parse(cluster.Tenant); err != nil {
			cancel()
			return nil, err
		}
		if cluster.SourceRevision < 1 || cluster.BackendLogicalID == "" {
			cancel()
			return nil, errors.New("Kubernetes source revision/backend binding required")
		}
		if _, exists := handlers[cluster.Tenant+"|"+cluster.ClusterUID]; exists {
			return nil, errors.New("duplicate tenant cluster configuration")
		}
		client, err := clusterClient(cluster)
		if err != nil {
			cancel()
			return nil, err
		}

		clients = append(clients, client.CloseIdleConnections)
		sourceRepo := evidence.Repository{Pool: pool}
		initialBinding, err := sourceRepo.RegisteredBinding(ctx, evidence.Binding{Tenant: cluster.Tenant, SourceID: cluster.SourceID, Revision: cluster.SourceRevision, SourceType: "kubernetes", BackendLogicalID: cluster.BackendLogicalID})
		if err != nil {
			cancel()
			return nil, err
		}
		if err := validateCollectorScope(cluster, initialBinding); err != nil {
			cancel()
			return nil, err
		}
		leaseNames := c.LeaseNames
		if cluster.Managed {
			leaseNames = []string{cluster.LeaseName}
		}
		if err := qualifyClusterClient(runContext, pool, client, cluster, initialBinding, leaseNames); err != nil {
			if cluster.Managed {
				client.CloseIdleConnections()
				continue
			}
			return nil, err
		}
		qualifiedClients[cluster.Tenant+"|"+cluster.ClusterUID] = client
		cluster.SourceScopeDigest = evidence.BindingScopeDigest(initialBinding)
		graphBindings := []evidence.Binding{initialBinding}
		group.Add(1)
		go func(cluster SP04Cluster) {
			defer group.Done()
			watchClusterCredential(runContext, runtime.Logger, cluster)
		}(cluster)
		for _, source := range c.Sources {
			if source.Binding.Tenant == cluster.Tenant && slices.Contains(source.Binding.ScopeMapping.Scopes["cluster"], cluster.ClusterUID) && (source.Name == "redfish" || source.Name == "deepflow") {
				graphBindings = append(graphBindings, source.Binding)
			}
		}
		validateSources := func(pass context.Context) error {
			if err := client.CheckCredential(pass); err != nil {
				return err
			}
			for _, b := range graphBindings {
				if err := sourceRepo.CheckBinding(pass, b); err != nil {
					return err
				}
			}
			return nil
		}
		g := graph.New(cluster.Tenant, cluster.ClusterUID, uuid.NewString(), kubernetes.CoreRequiredGVRs())
		lease := &graph.Lease{Client: client, Graph: g, Mirror: graph.Repository{Pool: pool}, Namespace: cluster.LeaseNamespace, Name: cluster.LeaseName, Endpoint: c.OwnerEndpoint, Logger: runtime.Logger}
		authorities := []graph.SourceAuthority{}
		for _, b := range graphBindings {
			authorities = append(authorities, graph.SourceAuthority{SourceRegistrationID: b.SourceID, Revision: b.Revision, ScopeDigest: evidence.BindingScopeDigest(b)})
		}
		handlers[cluster.Tenant+"|"+cluster.ClusterUID] = graph.InternalHandler{SourceAuthorities: authorities, Graph: g, Lease: lease, Key: key, Authorization: graph.Authorization{Pool: pool}, Trust: trust, ValidateSources: validateSources, Metrics: runtime.Metrics, Logger: runtime.Logger}
		archiveQueue := newProjectionArchiveQueue(runContext, cluster, g, archive, &group)
		if c.SP05 != nil && c.SP05.Enabled {
			startSP05OfficialObservations(runContext, archive, cluster, client, runtime, &group)
		}
		for _, gvr := range kubernetes.CoreRequiredGVRs() {
			gvr := gvr
			group.Add(1)
			go func() {
				defer group.Done()
				store := resourcestore.Repository{Pool: pool, ExpectedRevision: cluster.SourceRevision, BackendLogicalID: cluster.BackendLogicalID, CollectorID: uuid.New()}
				defer func() {
					stop, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					defer cancel()
					store.CoverageKind = "stop"
					_ = store.ObserveCoverage(stop, cluster.Tenant, cluster.SourceID, gvr, kubernetes.GVRState{LastError: "collector_stopped"})
				}()
				persistSnapshot := collectorSink(runContext, cluster, g, store, archiveQueue)
				sink := func(snapshot kubernetes.Snapshot) error {
					if err := client.CheckCredential(runContext); err != nil {
						return err
					}
					return persistSnapshot(snapshot)
				}
				if c.SP05 != nil && c.SP05.Enabled {
					sink = withSP05SnapshotInspection(sink, func(s kubernetes.Snapshot) error {
						return InspectSP05Snapshot(runContext, cluster, s, archive)
					})
				}
				var namespaces []string
				if gvr.Namespaced() {
					namespaces = cluster.Namespaces
				}
				for runContext.Err() == nil {
					collect := client.Run
					if cluster.ClusterWatch && gvr.Namespaced() {
						collect = client.RunClusterWatch
					}
					err := collect(runContext, gvr, namespaces, sink)
					if err != nil && runContext.Err() == nil {
						runtime.Metrics.RecordOperation("kubernetes", "query", "unavailable")
						runtime.Logger.WarnContext(runContext, "Kubernetes collection unavailable", slog.String("gvr", gvr.Path()), slog.Any("namespaces", namespaces), slog.String("errorClass", collectionErrorClass(err)), slog.String("error", err.Error()))
						select {
						case <-runContext.Done():
							return
						case <-time.After(time.Second):
						}
					}
				}

			}()
		}
		group.Add(1)
		go func() {
			defer group.Done()
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				deadline, done := context.WithTimeout(runContext, 3*time.Second)
				err := lease.Tick(deadline)
				done()
				result := "ok"
				if err != nil {
					result = "unavailable"
				}
				if err != nil && !g.Qualified(time.Now()) {
					runtime.Logger.WarnContext(runContext, "Graph ownership not ready", slog.Any("qualification", g.QualificationFailures(time.Now())))
				}
				runtime.Metrics.RecordOperation("graph", "query", result)
				select {
				case <-runContext.Done():
					g.InvalidateOwner()
					return
				case <-ticker.C:
				}
			}
		}()
	}
	adapters := map[string]evidence.Adapter{}
	analysisAdapters := map[string]*analytics.Victoria{}
	networkAdapters := map[string]*analytics.Network{}
sourceLoop:
	for _, source := range c.Sources {
		if source.Name != "victoriametrics" && source.Name != "victorialogs" && source.Name != "redfish" && source.Name != "deepflow" {
			cancel()
			return nil, errors.New("SP04 source adapter configuration is not qualified")
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		client := &http.Client{Transport: transport}
		if source.CAFile != "" {
			raw, err := os.ReadFile(source.CAFile)
			if err != nil {
				cancel()
				return nil, err
			}
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM(raw) {
				cancel()
				return nil, errors.New("source CA invalid")
			}
			transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}
			client.Transport = transport
		}
		clients = append(clients, transport.CloseIdleConnections)
		if source.Managed {
			allowed, err := egress.AllowedCIDRs(os.Getenv("SOURCE_ALLOWED_CIDRS"))
			if err != nil {
				cancel()
				return nil, err
			}
			ports, err := egress.AllowedPorts(os.Getenv("SOURCE_ALLOWED_PORTS"))
			if err != nil {
				cancel()
				return nil, err
			}
			guarded, err := egress.GuardClient(client, allowed, ports)
			if err != nil {
				cancel()
				return nil, err
			}
			clients = append(clients, guarded.CloseIdleConnections)
			client.Transport = managedCredentialTransport{base: guarded.Transport, file: source.CredentialFile}
			client.CheckRedirect = guarded.CheckRedirect
		} else if source.CredentialFile != "" {
			base := client.Transport
			if base == nil {
				base = http.DefaultTransport
			}
			if source.Name == "victoriametrics" || source.Name == "victorialogs" {
				client.Transport = httpSourceTransport{base, source.CredentialFile}
			} else {
				client.Transport = tokenTransport{base, source.CredentialFile}
			}
		}
		source.Binding.SourceType = source.Name
		repo := evidence.Repository{Pool: pool}
		if source.Name == "deepflow" || source.Name == "redfish" {
			var adapter, candidate evidence.Adapter
			if source.Name == "deepflow" {
				var mappings deepflow.Mapper
				switch source.Mode {
				case "fixture_only":
					if source.DeepFlowLive != nil {
						cancel()
						return nil, errors.New("fixture DeepFlow cannot use live identity configuration")
					}
					frozen := deepflow.FrozenMappings{}
					for _, e := range source.FrozenEndpoints {
						if _, exists := frozen[e.CanonicalID]; exists {
							cancel()
							return nil, errors.New("conflicting DeepFlow fixture identities")
						}
						frozen[e.CanonicalID] = e
					}
					mappings = frozen
				case "live":
					if source.DeepFlowLive == nil || len(source.FrozenEndpoints) != 0 {
						cancel()
						return nil, errors.New("live DeepFlow requires native identity configuration")
					}
					var native *kubernetes.Client
					for _, cluster := range c.Clusters {
						if cluster.Tenant == source.Binding.Tenant && cluster.ClusterUID == source.DeepFlowLive.ClusterUID {
							native = qualifiedClients[cluster.Tenant+"|"+cluster.ClusterUID]
							break
						}
					}
					if native == nil {
						if source.Managed {
							continue sourceLoop
						}
						cancel()
						return nil, errors.New("live DeepFlow has no matching native Kubernetes source")
					}
					mappings, err = deepflow.NewLiveMapper(*source.DeepFlowLive, source.Binding, native, client, repo.CheckBinding)
					if err != nil {
						cancel()
						return nil, err
					}
				default:
					cancel()
					return nil, errors.New("DeepFlow mode invalid")
				}
				adapter, err = deepflow.New(source.Binding, client, mappings, repo.Authorize, source.L7Context, source.Mode)
				if err != nil {
					cancel()
					return nil, err
				}
				candidate, err = deepflow.New(source.Binding, client, mappings, repo.CheckBinding, source.L7Context, source.Mode)
				if err != nil {
					cancel()
					return nil, err
				}

			} else {
				// Basic auth is injected only by Gofish's guarded GET transport.
				if wrapped, ok := client.Transport.(tokenTransport); ok {
					client.Transport = wrapped.base
				}
				if len(source.Binding.ScopeMapping.Scopes["cluster"]) != 1 {
					cancel()
					return nil, errors.New("Redfish scope unverified")
				}
				config := redfish.Config{Endpoint: source.Binding.Endpoint, Tenant: source.Binding.Tenant, Scope: source.Binding.ScopeMapping.Scopes["cluster"][0], SourceID: source.Binding.SourceID, CredentialFile: source.CredentialFile, Client: client}
				config.Diagnostics = c.SP05 != nil && c.SP05.Enabled
				adapter = &redfish.Adapter{Binding: source.Binding, Config: config, Authorize: repo.Authorize, Mode: source.Mode}
				candidate = &redfish.Adapter{Binding: source.Binding, Config: config, Authorize: repo.CheckBinding, Mode: source.Mode}
			}
			if source.Managed && source.Name == "redfish" && source.ScopeProbe == nil {
				renewSourceProof(runContext, &group, source.Binding.SourceID, func(proofContext context.Context) error {
					inventory, err := candidate.(*redfish.Adapter).Collect(proofContext)
					if err != nil || inventory.Partial {
						return evidence.ErrScopeUnverified
					}
					for _, entity := range inventory.Entities {
						if entity.Kind != "PhysicalServer" {
							continue
						}
						now := time.Now().UTC()
						probe := evidence.Query{ResourceCanonicalID: entity.CanonicalID, Template: "hardware-inventory/v1", From: now.Add(-time.Minute), To: now, Limit: 1, Scope: graph.Scope{Tenant: source.Binding.Tenant, Cluster: source.Binding.ScopeMapping.Scopes["cluster"][0], ClusterScoped: true, Resources: []string{entity.CanonicalID}, AuthorizationRevision: "source-isolation-probe"}}
						return repo.VerifyAdapter(proofContext, source.Binding, candidate, probe)
					}
					return evidence.ErrScopeUnverified
				}, handlers, source.Binding, runtime)
			}
			if source.Managed && source.Name == "deepflow" && source.ScopeProbe == nil {
				renewSourceProof(runContext, &group, source.Binding.SourceID, func(proofContext context.Context) error {
					probe, err := managedSourceProbe(proofContext, pool, source.Binding)
					if err != nil {
						return err
					}
					return repo.VerifyAdapter(proofContext, source.Binding, candidate, probe)
				}, handlers, source.Binding, runtime)
			}
			if source.ScopeProbe != nil && len(source.Binding.ScopeMapping.Scopes["cluster"]) > 0 {
				probe := *source.ScopeProbe
				probe.Scope = graph.Scope{Tenant: source.Binding.Tenant, Cluster: source.Binding.ScopeMapping.Scopes["cluster"][0], Namespaces: source.Binding.ScopeMapping.Scopes["namespace"], ClusterScoped: source.Name == "redfish", AuthorizationRevision: "source-isolation-probe"}
				renewSourceProof(runContext, &group, source.Binding.SourceID, func(proofContext context.Context) error {
					currentProbe := probe
					if source.Name == "redfish" {
						// Inventory is a current observation, not a historic query.
						// Renew with the same bounded duration and immutable identity.
						currentProbe.To = time.Now().UTC()
						currentProbe.From = currentProbe.To.Add(-probe.To.Sub(probe.From))
					}
					if source.Name == "deepflow" && source.Mode == "live" {
						currentProbe.To = time.Now().UTC()
						currentProbe.From = currentProbe.To.Add(-probe.To.Sub(probe.From))
					}
					if err := repo.VerifyAdapter(proofContext, source.Binding, candidate, currentProbe); err != nil {
						return err
					}
					return nil
				}, handlers, source.Binding, runtime)
				if source.Name == "deepflow" && source.Mode == "live" && source.L7Context {
					// L7 has its own expiring proof. Missing application traffic
					// must disable L7 without invalidating native Graph/L4 reads.
					renewSourceProof(runContext, &group, source.Binding.SourceID+"/l7", func(proofContext context.Context) error {
						if source.L7ScopeProbe == nil {
							return errors.New("live L7 requires separate nonempty scope probe")
						}
						l7Probe := *source.L7ScopeProbe
						l7Probe.Scope = probe.Scope
						l7Probe.To = time.Now().UTC()
						l7Probe.From = l7Probe.To.Add(-source.L7ScopeProbe.To.Sub(source.L7ScopeProbe.From))
						return adapter.(*deepflow.Adapter).QualifyL7(proofContext, l7Probe)
					}, nil, source.Binding, runtime)
				}
			}
			if hardwareAdapter, ok := adapter.(*redfish.Adapter); ok {
				if owner, found := handlers[source.Binding.Tenant+"|"+hardwareAdapter.Config.Scope]; found {
					collectHardware(runContext, &group, hardwareAdapter, owner.Graph, resourcestore.Repository{Pool: pool, ExpectedRevision: source.Binding.Revision, BackendLogicalID: source.Binding.BackendLogicalID}, archive, runtime.Metrics)
				}
			}
			adapters[source.Binding.SourceID] = adapter
			if df, ok := adapter.(*deepflow.Adapter); ok && len(source.AnalysisQualifications) > 0 {
				networkAdapters[source.Binding.SourceID] = analytics.NewNetwork(df, source.AnalysisQualifications)
			}
			continue
		}
		adapter, err := evidence.NewVictoria(source.Name, source.Binding, client, (evidence.Repository{Pool: pool}).Authorize)
		if err != nil {
			cancel()
			return nil, err
		}
		if len(source.AnalysisQualifications) > 0 {
			analysisAdapter, err := analytics.NewVictoria(source.Binding, client, (evidence.Repository{Pool: pool}).Authorize, source.AnalysisQualifications)
			if err != nil {
				cancel()
				return nil, err
			}
			analysisAdapters[source.Binding.SourceID] = analysisAdapter
			if analysisAdapter.ContinuousLogs() || analysisAdapter.ContinuousMetrics() {
				group.Add(1)
				go func() {
					defer group.Done()
					ticker := time.NewTicker(10 * time.Second)
					defer ticker.Stop()
					for {
						if analysisAdapter.ContinuousMetrics() {
							_ = analysisAdapter.RefreshContinuousMetrics(runContext)
						} else {
							_ = analysisAdapter.RefreshContinuousLogs(runContext)
						}
						select {
						case <-runContext.Done():
							return
						case <-ticker.C:
						}
					}
				}()
			}
		}
		if source.Managed && source.ScopeProbe == nil {
			renewSourceProof(runContext, &group, source.Binding.SourceID, func(proofContext context.Context) error {
				probe, err := managedSourceProbe(proofContext, pool, source.Binding)
				if err != nil {
					return err
				}
				return repo.VerifyVictoria(proofContext, adapter, probe)
			}, handlers, source.Binding, runtime)
		}
		if source.ScopeProbe != nil && len(source.Binding.ScopeMapping.Scopes["cluster"]) > 0 {
			probe := *source.ScopeProbe
			probe.Scope = graph.Scope{Tenant: source.Binding.Tenant, Cluster: source.Binding.ScopeMapping.Scopes["cluster"][0], Namespaces: source.Binding.ScopeMapping.Scopes["namespace"], ClusterScoped: false, AuthorizationRevision: "source-isolation-probe"}
			renewSourceProof(runContext, &group, source.Binding.SourceID, func(proofContext context.Context) error {
				currentProbe := probe
				if source.Binding.KubernetesLogArchive() || source.Binding.KubernetesMetrics() {
					currentProbe.To = time.Now().UTC()
					currentProbe.From = currentProbe.To.Add(-time.Minute)
				}
				verify := func(ctx context.Context, candidate evidence.Query) error {
					return (evidence.Repository{Pool: pool}).VerifyVictoria(ctx, adapter, candidate)
				}
				if source.Binding.KubernetesLogArchive() || source.Binding.KubernetesMetrics() {
					owner, ok := handlers[source.Binding.Tenant+"|"+source.Binding.ScopeMapping.Scopes["cluster"][0]]
					if !ok {
						return evidence.ErrScopeUnverified
					}
					return verifyCurrentVictoriaProbe(proofContext, source.Binding, currentProbe, owner.Graph, verify)
				}
				return verify(proofContext, currentProbe)
			}, handlers, source.Binding, runtime)
		}
		adapters[source.Binding.SourceID] = adapter
	}
	group.Add(1)
	go func() {
		defer group.Done()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			pass, done := context.WithTimeout(runContext, 8*time.Second)
			err := archive.MaintenancePass(pass, adapters)
			done()
			status := "ok"
			if err != nil {
				status = "unavailable"
			}
			runtime.Metrics.RecordOperation("archive", "write", status)
			select {
			case <-runContext.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	if err := startSP05Worker(runContext, pool, archive, c, handlers, adapters, runtime, &group); err != nil {
		return nil, err
	}
	logClusters := map[string]SP04Cluster{}
	for _, cluster := range c.Clusters {
		logClusters[cluster.Tenant+"|"+cluster.ClusterUID] = cluster
	}
	startObservationQueries(runContext, pool, c, analysisAdapters, handlers, &group)
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !runtimeLicenseAllowed(runContext) && r.URL.Path != "/internal/v1/audit:verify" && r.URL.Path != "/internal/v1/evidence:read" {
			http.Error(w, "LICENSE_REQUIRED", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/internal/v1/observability:request" {
			serveObservationRequest(w, r, trust, key, pool, analysisAdapters, handlers, logClusters)
			return
		}
		if r.URL.Path == "/internal/v1/analysis:query" {
			serveWorkerAnalysis(w, r, trust, key, pool, analysisAdapters, handlers, adapters, networkAnalysisRuntime{Adapters: networkAdapters, Archive: archive})
			return
		}
		if r.URL.Path == "/internal/v1/audit:verify" {
			var verifier AuditRangeVerifier
			if len(auditVerifier) > 0 {
				verifier = auditVerifier[0]
			}
			serveWorkerAudit(w, r, trust, key, pool, c.Namespace, verifier)
			return
		}
		if r.URL.Path == "/internal/v1/evidence:query" || r.URL.Path == "/internal/v1/evidence:read" {
			serveWorkerEvidence(w, r, trust, key, pool, adapters, archive, handlers, runtime.Metrics)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
		if err != nil || len(raw) > 64<<10 {
			w.WriteHeader(400)
			return
		}
		var query graph.Query
		if json.Unmarshal(raw, &query) != nil {
			w.WriteHeader(400)
			return
		}
		handler, ok := handlers[query.Scope.Tenant+"|"+query.Scope.Cluster]
		if !ok {
			w.WriteHeader(503)
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		handler.ServeHTTP(w, r)
	})
	listener, err := net.Listen("tcp", c.ListenAddress)
	if err != nil {
		cancel()
		group.Wait()
		return nil, err
	}
	server := &http.Server{Handler: dispatch, TLSConfig: tlsConfig, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	group.Add(1)
	go func() {
		defer group.Done()
		if err := server.Serve(tls.NewListener(listener, tlsConfig)); err != nil && !errors.Is(err, http.ErrServerClosed) {
			runtime.Metrics.RecordOperation("graph", "error", "unavailable")
			cancel()
		}
	}()
	initialized = true
	return func() {
		cancel()
		shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
		group.Wait()
		closeClients()
	}, nil
}
func serveWorkerEvidence(w http.ResponseWriter, r *http.Request, trust auth.WorkloadTrust, key ed25519.PublicKey, pool *pgxpool.Pool, adapters map[string]evidence.Adapter, archive *evidence.ArchiveService, handlers map[string]graph.InternalHandler, metrics *observability.Metrics) {
	fail := func(status int, code string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"code": code})
	}
	if r.Method != "POST" || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		fail(403, "FORBIDDEN")
		return
	}
	if _, err := auth.VerifyWorkload(auth.WithWorkloadTrust(r.Context(), trust), r.TLS.PeerCertificates[0]); err != nil {
		fail(403, "FORBIDDEN")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		fail(400, "INVALID_ARGUMENT")
		return
	}
	audience := "platform-evidence-query"
	if r.URL.Path == "/internal/v1/evidence:read" {
		audience = "platform-evidence-read"
	}
	claims, err := graph.VerifyContext(key, r.Header.Get("X-Graph-Context"), audience, raw)
	if err != nil {
		fail(403, "FORBIDDEN")
		return
	}
	var q struct {
		EvidenceID string         `json:"evidenceId"`
		SourceID   string         `json:"sourceRegistrationId"`
		Query      evidence.Query `json:"query"`
	}
	if json.Unmarshal(raw, &q) != nil {
		fail(400, "INVALID_ARGUMENT")
		return
	}
	scope, err := (graph.Authorization{Pool: pool}).EffectiveClaim(r.Context(), claims)
	if err != nil || !claims.AllowsCurrent(scope) {
		fail(409, "STALE_CONTEXT")
		return
	}
	scope = claims.Scope
	if r.URL.Path == "/internal/v1/evidence:read" {
		var read struct {
			EvidenceID string `json:"evidenceId"`
		}
		if json.Unmarshal(raw, &read) != nil {
			fail(400, "INVALID_ARGUMENT")
			return
		}
		id, err := uuid.Parse(read.EvidenceID)
		if err != nil {
			fail(400, "INVALID_ARGUMENT")
			return
		}
		tenant := uuid.MustParse(scope.Tenant)
		metadata, err := (evidence.Repository{Pool: pool}).Get(r.Context(), tenant, id, scope)
		if err != nil {
			fail(403, "FORBIDDEN")
			return
		}
		readContext, readCancel := context.WithDeadline(r.Context(), claims.Deadline)
		defer readCancel()
		plain, ref, err := archive.Read(readContext, tenant, id)
		if err != nil {
			fail(503, "SOURCE_CAPABILITY_UNAVAILABLE")
			return
		}
		current, err := (graph.Authorization{Pool: pool}).EffectiveClaim(r.Context(), claims)
		if err != nil || !claims.AllowsCurrent(current) {
			fail(409, "STALE_CONTEXT")
			return
		}
		metadata.ArchiveRef = &ref
		metadata.FactSlice = json.RawMessage(plain)
		w.Header().Set("Content-Type", "application/json")
		writeEvidenceContract(w, metadata, "https://ops.local/schemas/evidence/v2", fail)
		return
	}
	q.Query.Scope = scope
	adapter, ok := adapters[q.SourceID]
	if !ok {
		fail(503, "SOURCE_SCOPE_UNVERIFIED")
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), claims.Deadline)
	defer cancel()
	requestedID, err := uuid.Parse(q.EvidenceID)
	if err != nil || requestedID == uuid.Nil {
		fail(400, "INVALID_ARGUMENT")
		return
	}
	// A replay revalidates source capability and current authorization, then
	// reads the original immutable archive rather than re-running a mutable query.
	previous, getErr := (evidence.Repository{Pool: pool}).Get(ctx, uuid.MustParse(scope.Tenant), requestedID, scope)
	var result evidence.Result
	if getErr == nil && previous.ReplayState == "archived_verified" {
		if previous.SourceRegistrationID != q.SourceID || previous.ResourceCanonicalID != q.Query.ResourceCanonicalID || previous.EffectiveScope.AuthorizationRevision != scope.AuthorizationRevision {
			fail(409, "STALE_CONTEXT")
			return
		}
		if _, err := adapter.Capabilities(ctx); err != nil {
			fail(503, "SOURCE_SCOPE_UNVERIFIED")
			return
		}
		data, ref, err := archive.Read(ctx, uuid.MustParse(scope.Tenant), requestedID)
		if err != nil {
			fail(503, "SOURCE_CAPABILITY_UNAVAILABLE")
			return
		}
		previous.Data = data
		previous.ArchiveRef = &ref
		result = evidence.Result{SchemaVersion: "evidence-result/v2", Evidence: []evidence.Evidence{previous}, Freshness: "stale", Warnings: []string{"idempotent_archive_replay"}, DegradedSources: []string{}, QueryHash: previous.QueryHash}
	} else {
		result, err = adapter.Query(ctx, q.Query)
	}
	if err != nil {
		if errors.Is(err, deepflow.ErrDisabled) {
			fail(409, "CAPABILITY_DISABLED")
		} else if errors.Is(err, evidence.ErrBudget) {
			fail(429, "BUDGET_EXHAUSTED")
		} else if errors.Is(err, evidence.ErrScopeUnverified) {
			fail(503, "SOURCE_SCOPE_UNVERIFIED")
		} else {
			fail(400, "INVALID_ARGUMENT")
		}
		return
	}
	if adapter.Name() == "deepflow" && getErr != nil {
		if handler, exists := handlers[scope.Tenant+"|"+scope.Cluster]; exists {
			edges, edgeErr := deepflow.NetworkRelations(result)
			if edgeErr == nil {
				edgeErr = handler.Graph.ObserveExternalSource(handler.Graph.OwnerEpoch(), q.SourceID, edges)
			}
			// A missing communicates_with projection silently degrades every
			// later network plan to L4 detail reads, so record why it failed.
			slog.Info("deepflow relation projection", "edges", len(edges), "error", fmt.Sprint(edgeErr))
			if edgeErr != nil {
				result.Partial = true
				result.Warnings = append(result.Warnings, "network_graph_projection_unavailable")
			}
		}
	}

	for i := range result.Evidence {
		e := &result.Evidence[i]
		e.EvidenceID = q.EvidenceID
		if e.ReplayState == "archived_verified" && e.ArchiveRef != nil {
			continue
		}
		if err := archive.CaptureQuery(ctx, *e, q.Query.Namespace, e.EvaluatedAt.Add(181*24*time.Hour), q.Query); err != nil {
			result.Partial = true
			stored, storedErr := (evidence.Repository{Pool: pool}).Get(ctx, uuid.MustParse(e.TenantID), uuid.MustParse(e.EvidenceID), scope)
			warning := "archive_pending"
			e.ReplayState = "archive_pending"
			if storedErr != nil || stored.ReplayState == "unavailable" {
				e.ReplayState = "unavailable"
				warning = "archive_intent_unavailable"
			}
			result.Warnings = append(result.Warnings, warning)
			result.DegradedSources = append(result.DegradedSources, "archive")
		} else {
			e.ReplayState = "archived_verified"
			_, ref, err := archive.Read(ctx, uuid.MustParse(e.TenantID), uuid.MustParse(e.EvidenceID))
			if err != nil {
				e.ReplayState = "unavailable"
				result.Partial = true
				result.DegradedSources = append(result.DegradedSources, "archive")
				result.Warnings = append(result.Warnings, "archive_verification_failed")
			} else {
				e.ArchiveRef = &ref
			}
		}
	}
	for i := range result.Evidence {
		result.Evidence[i].FactSlice = json.RawMessage(result.Evidence[i].Data)
	}
	current, err := (graph.Authorization{Pool: pool}).EffectiveClaim(ctx, claims)
	if err != nil || !claims.AllowsCurrent(current) {
		fail(409, "STALE_CONTEXT")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if writeEvidenceContract(w, result, "https://ops.local/schemas/evidence-result/v2", fail) {
		metrics.ObserveQuery("evidence", result.Partial || len(result.DegradedSources) > 0, result.Freshness)
	}
}

func writeEvidenceContract(w http.ResponseWriter, value any, schema string, fail func(int, string)) bool {
	raw, err := json.Marshal(value)
	if err != nil || contract.Validate(schema, raw) != nil {
		fail(503, "SOURCE_CAPABILITY_UNAVAILABLE")
		return false
	}
	_, _ = w.Write(raw)
	return true
}

// Source proof has a bounded lease of its own. An ingestion race or outage at
// startup keeps capability disabled and is retried; it never grants on an empty
// canary or silently relies on the declarative registration scope.
func renewSourceProof(ctx context.Context, group *sync.WaitGroup, source string, verify func(context.Context) error, handlers map[string]graph.InternalHandler, binding evidence.Binding, runtime *observability.Runtime) {
	group.Add(1)
	go func() {
		defer group.Done()
		for ctx.Err() == nil {
			// One verification attempt covers a complete identity fence on a
			// loaded single-node host; the retry cadence below still applies.
			bounded, cancel := context.WithTimeout(ctx, 12*time.Second)
			err := verify(bounded)
			cancel()
			delay := 15 * time.Minute
			if binding.SourceType == "deepflow" || (binding.KubernetesLogArchive() || binding.KubernetesMetrics()) {
				delay = time.Minute
			}
			reason := ""
			result := "ok"
			if err != nil {
				delay = 2 * time.Second
				reason = "source_scope_unverified"
				result = "unavailable"
			}
			for _, cluster := range binding.ScopeMapping.Scopes["cluster"] {
				if h, ok := handlers[binding.Tenant+"|"+cluster]; ok {
					h.Graph.SetSourceDegraded(source+"/proof", reason)
				}
			}
			runtime.Metrics.RecordOperation("evidence", "query", result)
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
	}()
}

func collectionErrorClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, evidence.ErrScopeUnverified):
		return "source_scope_unverified"
	case errors.Is(err, graph.ErrStale):
		return "generation_changed"
	case errors.Is(err, evidence.ErrBudget):
		return "budget_exhausted"
	case strings.Contains(err.Error(), "IDEMPOTENCY_CONFLICT"):
		return "idempotency_conflict"
	case strings.Contains(err.Error(), "projection archive identity conflict"):
		return "projection_identity_conflict"
	default:
		return fmt.Sprintf("%T", err)
	}
}
