package e2b

import (
	"context"
	"net/url"
	"testing"
	"time"
)

func TestListCursorTiesQueryAndBindingScope(t *testing.T) {
	s, db, _, a := fixture(t, 3)
	ctx := context.Background()
	var ids []string
	for i := 0; i < 2; i++ {
		box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base", Metadata: map[string]string{"tag": "测试%+=value"}}, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, box.SandboxID)
	}
	tied := time.Now().UTC()
	for _, id := range ids {
		v, err := db.E2BSandbox(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		v.FirstReadyAt = &tied
		if err = db.SaveE2BSandbox(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	// SDK metadata query uses an additional percent-escape layer.
	metadata := url.Values{url.QueryEscape("tag"): []string{url.QueryEscape("测试%+=value")}}.Encode()
	query := url.Values{"limit": []string{"1"}, "metadata": []string{metadata}}
	first, next, total, err := s.List(ctx, a, query)
	if err != nil || len(first) != 1 || next == "" || total != 2 {
		t.Fatalf("first page: %d %d %v", len(first), total, err)
	}
	query.Set("nextToken", next)
	second, more, total, err := s.List(ctx, a, query)
	if err != nil || len(second) != 1 || more != "" || total != 2 || first[0].SandboxID == second[0].SandboxID {
		t.Fatalf("tied page lost or repeated item: %v", err)
	}
	query.Set("limit", "2")
	if _, _, _, err = s.List(ctx, a, query); status(err) != 400 {
		t.Fatal("cursor accepted changed query", err)
	}
	query.Set("limit", "1")
	foreign := *a.Binding
	foreign.ID = "another-binding"
	other := a
	other.Binding = &foreign
	if _, _, _, err = s.List(ctx, other, query); status(err) != 400 {
		t.Fatal("cursor accepted foreign binding", err)
	}
	query.Set("nextToken", "invalid%cursor")
	if _, _, _, err = s.List(ctx, a, query); status(err) != 400 {
		t.Fatal("malformed cursor accepted", err)
	}
}
