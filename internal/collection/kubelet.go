// Package collection adapts UID-bearing native kubelet summary samples to Prometheus.
package collection

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Summary struct {
	Pods []struct {
		PodRef     struct{ Name, Namespace, UID string }
		Containers []struct {
			Name string
			CPU  struct {
				Time                 time.Time
				UsageCoreNanoSeconds *uint64
			}
			Memory struct {
				Time            time.Time
				WorkingSetBytes *uint64
			}
		}
	}
}

func Samples(raw []byte, namespace string, now time.Time) ([]byte, error) {
	var s Summary
	if len(raw) > 8<<20 || json.Unmarshal(raw, &s) != nil || len(s.Pods) > 4096 {
		return nil, errors.New("invalid kubelet summary")
	}
	var out strings.Builder
	for _, p := range s.Pods {
		if p.PodRef.Namespace != namespace {
			continue
		}
		if _, err := uuid.Parse(p.PodRef.UID); err != nil || p.PodRef.Name == "" || len(p.Containers) > 100 {
			return nil, errors.New("invalid native Pod identity")
		}
		for _, c := range p.Containers {
			if c.Name == "" {
				return nil, errors.New("missing native container identity")
			}
			labels := "{namespace=" + strconv.Quote(namespace) + ",pod=" + strconv.Quote(p.PodRef.Name) + ",uid=" + strconv.Quote(p.PodRef.UID) + ",container=" + strconv.Quote(c.Name) + "}"
			fresh := func(at time.Time) bool {
				return !at.IsZero() && !at.After(now.Add(5*time.Second)) && now.Sub(at) <= 45*time.Second
			}
			if c.CPU.UsageCoreNanoSeconds != nil && fresh(c.CPU.Time) {
				fmt.Fprintf(&out, "container_cpu_usage_seconds_total%s %.9f %d\n", labels, float64(*c.CPU.UsageCoreNanoSeconds)/1e9, c.CPU.Time.UnixMilli())
			}
			if c.Memory.WorkingSetBytes != nil && fresh(c.Memory.Time) {
				fmt.Fprintf(&out, "container_memory_working_set_bytes%s %d %d\n", labels, *c.Memory.WorkingSetBytes, c.Memory.Time.UnixMilli())
			}
		}
	}
	if out.Len() == 0 {
		return nil, errors.New("no fresh native UID-bearing samples")
	}
	return []byte(out.String()), nil
}

func Run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("kubelet-stats-exporter", flag.ContinueOnError)
	endpoint := flags.String("endpoint", "", "native HTTPS kubelet /stats/summary endpoint")
	ca := flags.String("ca-file", "", "independently trusted kubelet CA")
	server := flags.String("server-name", "", "verified native kubelet DNS name")
	token := flags.String("token-file", "", "rotating projected ServiceAccount token")
	namespace := flags.String("namespace", "", "explicit collection namespace")
	listen := flags.String("listen", "127.0.0.1:8082", "listener protected by namespace NetworkPolicy")
	if err := flags.Parse(args); err != nil {
		return err
	}
	u, err := url.Parse(*endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/stats/summary" || *namespace == "" || *token == "" || *server == "" || flags.NArg() != 0 {
		return errors.New("explicit native kubelet scope and credentials required")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsPrivate() {
		return errors.New("kubelet address must be private")
	}
	raw, err := os.ReadFile(*ca)
	if err != nil {
		return errors.New("kubelet CA unavailable")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return errors.New("invalid kubelet CA")
	}
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: *server, MinVersion: tls.VersionTLS12}}}
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// Read on every scrape so kubelet-rotated tokens do not become stale credentials.
		bearer, err := os.ReadFile(*token)
		if err != nil {
			http.Error(w, "native credential unavailable", 503)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "GET", u.String(), nil)
		if err != nil {
			http.Error(w, "native request invalid", 503)
			return
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(bearer)))
		response, err := client.Do(req)
		if err != nil {
			http.Error(w, "native statistics unavailable", 503)
			return
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			http.Error(w, "native statistics refused", 503)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
		if err != nil {
			http.Error(w, "native statistics unreadable", 503)
			return
		}
		samples, err := Samples(raw, *namespace, time.Now())
		if err != nil {
			http.Error(w, "native sample identity or freshness unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(samples)
	})
	srv := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	go func() {
		<-ctx.Done()
		bounded, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(bounded)
	}()
	err = srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
