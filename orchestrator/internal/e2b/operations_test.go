package e2b

import (
	"agentrally/orchestrator/internal/metadata"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuditAndMetricsNeverIncludeCallerPayload(t *testing.T) {
	s, _, _, a := fixture(t, 1)
	var audit bytes.Buffer
	s.Audit = slog.New(slog.NewJSONHandler(&audit, nil))
	handler := s.measure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recordScope(r.Context(), a, &metadata.E2BSandbox{ID: "sbx-safe", ClaimUID: "claim-safe"})
		w.WriteHeader(403)
	}))
	r := httptest.NewRequest("POST", "https://sdk/files?path=private-file&token=private-query", strings.NewReader("private-command private-env"))
	r.Header.Set("X-API-Key", "private-key")
	r.Header.Set("X-Access-Token", "private-grant")
	handler.ServeHTTP(httptest.NewRecorder(), r)
	var metrics bytes.Buffer
	if err := s.WriteMetrics(context.Background(), &metrics); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"private-file", "private-query", "private-command", "private-env", "private-key", "private-grant"} {
		if strings.Contains(audit.String()+metrics.String(), forbidden) {
			t.Fatalf("private input leaked: %s", forbidden)
		}
	}
	if !strings.Contains(audit.String(), `"claimUID":"claim-safe"`) || !strings.Contains(metrics.String(), `operation="files",result="auth_denied"} 1`) {
		t.Fatalf("missing useful observation: %s / %s", &audit, &metrics)
	}
	if strings.Contains(metrics.String(), a.Binding.ID) {
		t.Fatal("unbounded identity metric label")
	}
}

func TestTerminalCollectionPreservesLiveSlotsAndIdempotency(t *testing.T) {
	s, db, _, a := fixture(t, 2)
	ctx := context.Background()
	old, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "old-operation")
	if err != nil {
		t.Fatal(err)
	}
	live, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "live-operation")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Kill(ctx, a, old.SandboxID); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileOne(ctx, old.SandboxID); err != nil {
		t.Fatal(err)
	}
	finishCleanup(t, s, old.SandboxID)
	now := time.Now().UTC()
	v, _ := db.E2BSandbox(ctx, old.SandboxID)
	past := now.Add(-25 * time.Hour)
	v.TerminalAt = &past
	if err = db.SaveE2BSandbox(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = db.CollectE2B(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err = db.E2BSandbox(ctx, v.ID); err != nil {
		t.Fatal("unexpired idempotency was collected", err)
	}
	op, _ := db.E2BOperation(ctx, v.OperationID)
	op.RetainUntil = now.Add(-time.Minute)
	if err = db.SaveE2BOperation(ctx, op); err != nil {
		t.Fatal(err)
	}
	if err = db.CollectE2B(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err = db.E2BSandbox(ctx, v.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("terminal alias retained: %v", err)
	}
	if _, err = db.E2BOperation(ctx, op.ID); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("operation retained: %v", err)
	}
	if _, err = db.E2BGrant(ctx, hash([]byte(old.EnvdAccessToken))); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("terminal grant retained: %v", err)
	}
	if _, _, err = s.DataAccess(ctx, live.EnvdAccessToken, live.SandboxID, "49983"); err != nil {
		t.Fatal("live execution lost", err)
	}
}

func TestAuthorityNormalizesHostRouting(t *testing.T) {
	for _, origin := range []string{"https://SDK.Example", "https://sdk.example:443", "http://sdk.example:80"} {
		if Authority(origin) != "sdk.example" {
			t.Fatal(origin, Authority(origin))
		}
	}
	if Authority("https://sdk.example:9443") == Authority("https://sdk.example") {
		t.Fatal("nondefault port lost")
	}
}
