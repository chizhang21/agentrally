// Package clusters loads public cluster identities. All execution-cluster
// operations travel through the Operator's outbound Connector.
package clusters

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/execution"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"

	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
)

type Config struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Cluster struct {
	Summary   api.Cluster
	Client    dynamic.Interface
	Execution execution.Transport
}
type Registry map[string]*Cluster

func Load(path string, broker *connector.Broker) (Registry, error) {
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
		if len(validation.IsDNS1123Label(c.ID)) != 0 || c.Name == "" || out[c.ID] != nil {
			return nil, fmt.Errorf("invalid or duplicate cluster ID %q", c.ID)
		}
		broker.Register(c.ID)
		out[c.ID] = &Cluster{Summary: api.Cluster{ID: c.ID, Name: c.Name}, Client: &connector.DynamicClient{Broker: broker, ClusterID: c.ID}}
	}
	return out, nil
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
