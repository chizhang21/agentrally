// Package clusters builds direct Kubernetes clients from administrator-mounted
// connection files. Credentials never appear in public cluster summaries.
package clusters

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/execution"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type Config struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kubeconfig string `json:"kubeconfig"`
	Context    string `json:"context,omitempty"`
}
type Cluster struct {
	Summary   api.Cluster
	Client    dynamic.Interface
	Execution execution.Transport
}
type Registry map[string]*Cluster

// ClientRate bounds control-plane requests for a protocol requiring multiple
// native identity reads per incoming request. Omission preserves native defaults.
type ClientRate struct {
	QPS   float32
	Burst int
}

func Load(path string, rates ...ClientRate) (Registry, error) {
	if len(rates) > 1 || len(rates) == 1 && (rates[0].QPS <= 0 || rates[0].Burst <= 0) {
		return nil, fmt.Errorf("invalid Kubernetes client request rate")
	}
	out := Registry{}
	if path == "" {
		return out, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open cluster configuration: %w", err)
	}
	defer file.Close()
	var configs []Config
	dec := json.NewDecoder(io.LimitReader(file, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&configs); err != nil {
		return nil, fmt.Errorf("invalid cluster configuration")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, fmt.Errorf("unexpected cluster configuration content")
	}
	for _, c := range configs {
		if len(validation.IsDNS1123Label(c.ID)) != 0 || c.Name == "" || !filepath.IsAbs(c.Kubeconfig) || out[c.ID] != nil {
			return nil, fmt.Errorf("invalid or duplicate cluster ID %q", c.ID)
		}
		cfg, err := Connection(c.Kubeconfig, c.Context)
		if err != nil {
			return nil, fmt.Errorf("cluster %s: %w", c.ID, err)
		}
		if len(rates) == 1 {
			cfg.QPS, cfg.Burst = rates[0].QPS, rates[0].Burst
		}
		client, err := dynamic.NewForConfig(cfg)
		if err != nil {
			return nil, fmt.Errorf("cluster %s: cannot initialize Kubernetes client", c.ID)
		}
		out[c.ID] = &Cluster{Summary: api.Cluster{ID: c.ID, Name: c.Name}, Client: client}
	}
	return out, nil
}

func Connection(path, contextName string) (*rest.Config, error) {
	raw, err := clientcmd.LoadFromFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot load kubeconfig")
	}
	for _, auth := range raw.AuthInfos {
		if auth.Exec != nil || auth.AuthProvider != nil || auth.TokenFile != "" || auth.ClientCertificate != "" || auth.ClientKey != "" || auth.Impersonate != "" || len(auth.ImpersonateGroups) != 0 || len(auth.ImpersonateUserExtra) != 0 {
			return nil, fmt.Errorf("kubeconfig must use embedded credentials without plugins, local credential files or impersonation")
		}
	}
	for _, c := range raw.Clusters {
		origin, err := url.Parse(c.Server)
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || c.InsecureSkipTLSVerify || c.CertificateAuthority != "" || c.ProxyURL != "" {
			return nil, fmt.Errorf("kubeconfig requires HTTPS, verified TLS and embedded CA data")
		}
	}
	cfg, err := clientcmd.NewNonInteractiveClientConfig(*raw, contextName, &clientcmd.ConfigOverrides{}, nil).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("cannot resolve kubeconfig context")
	}
	cfg.Timeout = 10 * time.Second
	cfg.UserAgent = "agentrally-orchestrator"
	return cfg, nil
}
func (r Registry) Sorted() []*Cluster {
	keys := make([]string, 0, len(r))
	for id := range r {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	out := make([]*Cluster, 0, len(keys))
	for _, id := range keys {
		out = append(out, r[id])
	}
	return out
}
