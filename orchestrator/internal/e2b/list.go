package e2b

import (
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type cursor struct {
	Binding, Query, ID  string
	Issued, Upper, Last time.Time
}

func (s *Service) List(ctx context.Context, a Access, q url.Values) ([]Detail, string, int, error) {
	invalid := func() ([]Detail, string, int, error) {
		return nil, "", 0, failure(400, "invalid_cursor", "Invalid list query or cursor")
	}
	for key := range q {
		switch key {
		case "limit", "nextToken", "metadata", "state", "startedAfter", "template", "order":
		default:
			return invalid()
		}
		if len(q[key]) != 1 {
			return invalid()
		}
	}
	limit := 100
	var err error
	if q.Get("limit") != "" {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return invalid()
		}
	}
	order := q.Get("order")
	if order == "" {
		order = "desc"
	}
	if order != "asc" && order != "desc" {
		return invalid()
	}
	pausedOnly := false
	if q.Get("state") != "" {
		running := false
		for _, state := range strings.Split(q.Get("state"), ",") {
			switch state {
			case "running":
				running = true
			case "paused":
			default:
				return invalid()
			}
		}
		pausedOnly = !running
	}
	var after time.Time
	if q.Get("startedAfter") != "" {
		after, err = time.Parse(time.RFC3339Nano, q.Get("startedAfter"))
		if err != nil {
			return invalid()
		}
	}
	meta := map[string]string{}
	if raw := q.Get("metadata"); raw != "" {
		values, err := url.ParseQuery(raw)
		if err != nil {
			return invalid()
		}
		for k, v := range values {
			if len(v) != 1 {
				return invalid()
			}
			key, e := url.QueryUnescape(k)
			if e != nil {
				return invalid()
			}
			value, e := url.QueryUnescape(v[0])
			if e != nil {
				return invalid()
			}
			meta[key] = value
		}
	}
	canonical := url.Values{}
	for k, v := range q {
		if k != "nextToken" {
			canonical[k] = v
		}
	}
	queryHash := hash([]byte(canonical.Encode()))
	now := time.Now().UTC()
	c := cursor{Binding: a.Binding.ID, Query: queryHash, Issued: now, Upper: now}
	if q.Get("nextToken") != "" {
		raw, e := base64.RawURLEncoding.DecodeString(q.Get("nextToken"))
		if e != nil || len(raw) > 4096 || strictJSON(strings.NewReader(string(raw)), &c) != nil || c.Binding != a.Binding.ID || c.Query != queryHash || c.Issued.After(now) || now.Sub(c.Issued) > 15*time.Minute || c.Upper.After(c.Issued) || c.Upper.IsZero() || c.Last.IsZero() || c.ID == "" {
			return invalid()
		}
	}
	all, err := s.Repository.E2BSandboxes(ctx, a.Binding.ID)
	if err != nil {
		return nil, "", 0, dep(err)
	}
	claims, err := s.Native.Clusters[a.Binding.ClusterID].Client.Resource(nativeapp.Instances).Namespace(a.Binding.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, "", 0, dep(err)
	}
	byName := map[string]*unstructured.Unstructured{}
	for i := range claims.Items {
		byName[claims.Items[i].GetName()] = &claims.Items[i]
	}
	total := 0
	items := []Detail{}
	for _, v := range all {
		if v.State != "Ready" || !now.Before(v.Deadline) || v.FirstReadyAt == nil {
			continue
		}
		obj := byName[v.ID]
		if obj == nil || string(obj.GetUID()) != v.ClaimUID || !nativeapp.OwnedInstance(obj, v) || fingerprint(obj) != v.Fingerprint || !nativeapp.ExecutionReady(obj, now) {
			continue
		}
		pod, _, _ := unstructured.NestedString(obj.Object, "status", "podUID")
		if pod != v.PodUID {
			continue
		}
		total++
		if pausedOnly || v.FirstReadyAt.After(c.Upper) || !after.IsZero() && !v.FirstReadyAt.After(after) || q.Get("template") != "" && q.Get("template") != v.TemplateID {
			continue
		}
		matches := true
		for k, val := range meta {
			if actual, ok := v.Metadata[k]; !ok || actual != val {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if !c.Last.IsZero() {
			cmp := compare(*v.FirstReadyAt, v.ID, c.Last, c.ID)
			if order == "asc" && cmp <= 0 || order == "desc" && cmp >= 0 {
				continue
			}
		}
		value, e := detail(&v)
		if e != nil {
			return nil, "", 0, e
		}
		items = append(items, value)
	}
	sort.Slice(items, func(i, j int) bool {
		cmp := compare(items[i].StartedAt, items[i].SandboxID, items[j].StartedAt, items[j].SandboxID)
		if order == "asc" {
			return cmp < 0
		}
		return cmp > 0
	})
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		c.Last = last.StartedAt
		c.ID = last.SandboxID
		raw, _ := json.Marshal(c)
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	return items, next, total, nil
}
func compare(a time.Time, aid string, b time.Time, bid string) int {
	if a.Before(b) {
		return -1
	}
	if a.After(b) {
		return 1
	}
	return strings.Compare(aid, bid)
}
