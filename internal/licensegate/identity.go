package licensegate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// KubernetesIdentity reads only namespaces/kube-system using the caller's
// CA-verified client and a projected token re-read on every request.
type KubernetesIdentity struct {
	Client    *http.Client
	Endpoint  string
	TokenFile string
}

func (s KubernetesIdentity) ConfirmIdentity(ctx context.Context) (string, error) {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || s.Client == nil {
		return "", errors.New("cluster identity endpoint invalid")
	}
	token, err := os.ReadFile(s.TokenFile)
	if err != nil || len(token) == 0 || len(token) > 16384 {
		return "", errors.New("cluster identity credential unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(s.Endpoint, "/")+"/api/v1/namespaces/kube-system", nil)
	if err != nil {
		return "", errors.New("cluster identity request invalid")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	client := *s.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return "", errors.New("cluster identity read failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", errors.New("cluster identity read refused")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return "", errors.New("cluster identity response invalid")
	}
	var obj struct {
		Metadata struct {
			Name string `json:"name"`
			UID  string `json:"uid"`
		} `json:"metadata"`
	}
	if json.Unmarshal(raw, &obj) != nil || obj.Metadata.Name != "kube-system" {
		return "", errors.New("cluster identity response invalid")
	}
	id, err := uuid.Parse(obj.Metadata.UID)
	if err != nil || id == uuid.Nil {
		return "", errors.New("cluster identity UID invalid")
	}
	return id.String(), nil
}
