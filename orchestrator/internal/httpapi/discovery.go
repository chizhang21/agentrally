package httpapi

import (
	"agentrally/api"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	if !current(r).PlatformAdmin {
		fail(w, http.StatusForbidden, "FORBIDDEN", "Administrator access is required")
		return
	}
	c := s.cluster(w, r)
	if c == nil {
		return
	}
	client := c.Client.Resource(capabilitiesGVR)
	// A new report can retire an old page between GETs. Start once more
	// from the summary so pages from two generations are never combined.
	for attempt := range 2 {
		root, err := client.Get(r.Context(), "cluster", metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			reply(w, 200, map[string]any{"items": []api.CapabilityDiscovery{}})
			return
		}
		if err != nil {
			problem(w, err)
			return
		}
		reader := discoveryReader{client: client}
		err = reader.collect(r.Context(), root, 0)
		if apierrors.IsNotFound(err) && attempt == 0 {
			continue
		}
		if err != nil {
			fail(w, 503, "DISCOVERY_INCOMPLETE", "Cannot read the complete kubecan report. Refresh to retry.")
			return
		}
		report := api.CapabilityDiscovery{
			Metadata: api.DiscoveryMetadata{Name: root.GetName(), Generation: root.GetGeneration()},
			Status:   reader.status,
		}
		reply(w, 200, map[string]any{"items": []api.CapabilityDiscovery{report}})
		return
	}
}

// Follow only the published summary's references. A list may include obsolete
// reports or exceed the Connector response limit before we can filter it.
type discoveryReader struct {
	client dynamic.ResourceInterface
	status api.DiscoveryStatus
}

type discoveryPage struct {
	api.DiscoveryStatus
	Pages     []string `json:"pages"`
	Fragments []string `json:"fragments"`
	Fragment  string   `json:"fragment"`
}

func (d *discoveryReader) collect(ctx context.Context, obj *unstructured.Unstructured, depth int) error {
	page, err := d.decode(ctx, obj, depth)
	if err != nil {
		return err
	}
	if page.Fragment != "" {
		var record api.DiscoveryStatus
		if err := json.Unmarshal([]byte(page.Fragment), &record); err != nil {
			return err
		}
		page = discoveryPage{DiscoveryStatus: record}
	}
	d.status.Conditions = append(d.status.Conditions, page.Conditions...)
	d.status.Facts.RuntimeClasses = append(d.status.Facts.RuntimeClasses, page.Facts.RuntimeClasses...)
	d.status.Facts.StorageClasses = append(d.status.Facts.StorageClasses, page.Facts.StorageClasses...)
	for _, name := range page.Pages {
		child, err := d.client.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if err := d.collect(ctx, child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// kubecan fragments a single oversized record into ordered UTF-8 chunks.
func (d *discoveryReader) decode(ctx context.Context, obj *unstructured.Unstructured, depth int) (discoveryPage, error) {
	var page discoveryPage
	if depth > 32 || obj.Object["status"] == nil {
		return page, errors.New("invalid discovery page")
	}
	data, err := json.Marshal(obj.Object["status"])
	if err != nil {
		return page, err
	}
	if err = json.Unmarshal(data, &page); err != nil || len(page.Fragments) == 0 {
		return page, err
	}
	var joined strings.Builder
	for _, name := range page.Fragments {
		child, err := d.client.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return page, err
		}
		part, err := d.decode(ctx, child, depth+1)
		if err != nil {
			return page, err
		}
		joined.WriteString(part.Fragment)
	}
	return discoveryPage{Fragment: joined.String()}, nil
}
