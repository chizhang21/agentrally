package connector

import (
	"agentrally/orchestrator/internal/testutil"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func testBroker(t *testing.T) *Broker {
	t.Helper()
	b := New(testutil.ManagementDatabase(t))
	b.Register("east")
	b.Register("west")
	return b
}

func beginPoll(t *testing.T, b *Broker, cluster, bearer string) <-chan struct {
	request *Request
	err     error
} {
	t.Helper()
	result := make(chan struct {
		request *Request
		err     error
	}, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	go func() {
		request, err := b.Poll(ctx, cluster, bearer)
		result <- struct {
			request *Request
			err     error
		}{request, err}
	}()
	deadline := time.After(time.Second)
	for !b.Online(cluster) {
		select {
		case <-deadline:
			t.Fatal("poll did not become active")
		case <-time.After(time.Millisecond):
		}
	}
	return result
}

func TestTokenScopeDeliveryAndUnknownOutcomeRecovery(t *testing.T) {
	ctx := context.Background()
	b := testBroker(t)
	value, issued, err := b.IssueToken(ctx, "east", "primary")
	if err != nil || b.Authenticate(ctx, "east", value) != nil || !errors.Is(b.Authenticate(ctx, "west", value), ErrUnauthorized) {
		t.Fatal("token was not bound to its cluster", err)
	}
	public, _ := json.Marshal(issued)
	if strings.Contains(string(public), value) || strings.Contains(string(public), issued.Hash) {
		t.Fatal("token or hash leaked in metadata")
	}

	poll := beginPoll(t, b, "east", value)
	type outcome struct {
		response Response
		err      error
	}
	result := make(chan outcome, 1)
	go func() {
		response, err := b.Execute(ctx, "east", Request{Method: "GET", Resource: "connectorcapabilities"})
		result <- outcome{response, err}
	}()
	delivery := <-poll
	if delivery.err != nil || delivery.request == nil || delivery.request.ID == "" {
		t.Fatal("request was not delivered", delivery.err)
	}
	// A real Kubernetes read may take longer than the online grace period.
	// The response ACK, not the original poll start, must refresh liveness.
	b.mu.Lock()
	b.sessions["east"].lastPoll = time.Now().Add(-time.Minute)
	b.mu.Unlock()
	ack := Response{ID: delivery.request.ID, Status: 200, Body: json.RawMessage(`{"resources":{}}`)}
	if err := b.Acknowledge(ctx, "east", ack); err != nil {
		t.Fatal(err)
	}
	if !b.Online("east") {
		t.Fatal("successful response ACK did not refresh Connector liveness")
	}
	got := <-result
	if got.err != nil || got.response.ID != ack.ID {
		t.Fatal("response did not reach caller", got.err)
	}
	if state, err := b.Store.ConnectorOperationState(ctx, "east", ack.ID); err != nil || state != "Responded" {
		t.Fatal("operation ledger did not confirm response", state, err)
	}

	poll = beginPoll(t, b, "east", value)
	requestCtx, cancel := context.WithCancel(ctx)
	go func() {
		response, err := b.Execute(requestCtx, "east", Request{Method: "POST", Resource: "agentgroups", Body: json.RawMessage(`{"metadata":{"name":"demo"}}`)})
		result <- outcome{response, err}
	}()
	delivery = <-poll
	if delivery.err != nil || delivery.request == nil {
		t.Fatal("write was not delivered", delivery.err)
	}
	cancel()
	got = <-result
	if !errors.Is(got.err, ErrOutcomeUnknown) {
		t.Fatal("delivered write was incorrectly considered safe to retry", got.err)
	}
	probe, stop := context.WithCancel(ctx)
	stop()
	if _, err := b.Poll(probe, "east", value); !errors.Is(err, context.Canceled) {
		t.Fatal("expired delivery blocked subsequent polls", err)
	}
	ack = Response{ID: delivery.request.ID, Status: 201, Body: json.RawMessage(`{"kind":"AgentGroup"}`)}
	if err := b.Acknowledge(ctx, "east", ack); err != nil {
		t.Fatal("late known response rejected", err)
	}
	if err := b.Acknowledge(ctx, "east", ack); err != nil {
		t.Fatal("duplicate response rejected", err)
	}
	ack.ID = "unknown-id"
	if err := b.Acknowledge(ctx, "east", ack); !errors.Is(err, ErrUnexpectedResponse) {
		t.Fatal("unknown response acknowledged", err)
	}
	if err := b.RevokeToken(ctx, "east", issued.ID); err != nil || !errors.Is(b.Authenticate(ctx, "east", value), ErrUnauthorized) {
		t.Fatal("revoked token remained valid", err)
	}
	if b.Online("east") {
		t.Fatal("revocation left the cluster accepting new operations")
	}
	if _, err := b.Execute(ctx, "east", Request{Method: "GET", Resource: "connectorcapabilities"}); !errors.Is(err, ErrOffline) {
		t.Fatal("revoked connection accepted an operation", err)
	}
}

func TestSecretCreationLedgerBindsBodyNameWithoutSavingValue(t *testing.T) {
	ctx := context.Background()
	b := testBroker(t)
	value, _, err := b.IssueToken(ctx, "east", "primary")
	if err != nil {
		t.Fatal(err)
	}
	poll := beginPoll(t, b, "east", value)
	result := make(chan error, 1)
	go func() {
		_, err := b.Execute(ctx, "east", Request{Method: "POST", Resource: "secrets", Namespace: "agentrally-demo", Body: json.RawMessage(`{"apiVersion":"v1","kind":"Secret","metadata":{"name":"key-v2","namespace":"agentrally-demo"},"data":{"token":"cHJpdmF0ZQ=="}}`)})
		result <- err
	}()
	delivery := <-poll
	if delivery.err != nil || delivery.request == nil {
		t.Fatal("Secret creation request was not delivered", delivery.err)
	}
	if err := b.Acknowledge(ctx, "east", Response{ID: delivery.request.ID, Status: 201, Body: json.RawMessage(`{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"key-v2"}}`)}); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	owned, err := b.Store.CreatedSecretOperation(ctx, "east", "agentrally-demo", "key-v2", delivery.request.ID)
	if err != nil || !owned {
		t.Fatal("Secret creation ledger lost the body name", err)
	}
	foreign, err := b.Store.CreatedSecretOperation(ctx, "east", "agentrally-demo", "other", delivery.request.ID)
	if err != nil || foreign {
		t.Fatal("creation record matched another Secret", err)
	}
}

func TestRevocationStopsThePollThatOwnsTheCredential(t *testing.T) {
	b := testBroker(t)
	ctx := t.Context()
	primary, token, err := b.IssueToken(ctx, "east", "primary")
	if err != nil || b.Authenticate(ctx, "east", primary) != nil {
		t.Fatal("cannot authenticate primary", err)
	}
	poll := beginPoll(t, b, "east", primary)
	replacement, _, err := b.IssueToken(ctx, "east", "replacement")
	if err != nil || b.Authenticate(ctx, "east", replacement) != nil {
		t.Fatal("cannot authenticate replacement", err)
	}

	// A second credential can authenticate while the first long poll is open.
	// It must not change which credential owns that poll.
	if _, err := b.Poll(ctx, "east", replacement); !errors.Is(err, ErrBusy) {
		t.Fatal("replacement interrupted the active poll", err)
	}
	if err := b.RevokeToken(ctx, "east", token.ID); err != nil {
		t.Fatal(err)
	}
	if b.Online("east") {
		t.Fatal("revoked long poll still accepts work after rotation")
	}
	if result := <-poll; !errors.Is(result.err, ErrUnauthorized) || result.request != nil {
		t.Fatal("revocation did not stop the original poll", result.err)
	}

	// A caller can finish writing the ledger after revocation and enqueue
	// its old request before it notices that the session has ended.
	s := b.sessions["east"]
	s.pending <- &operation{revoked: s.revoked, request: Request{Method: "POST", Resource: "secrets"}}
	next := beginPoll(t, b, "east", replacement)
	done := make(chan error, 1)
	go func() {
		_, err := b.Execute(ctx, "east", Request{Method: "GET", Resource: "agentgroups"})
		done <- err
	}()
	got := <-next
	if got.err != nil || got.request == nil || got.request.Resource != "agentgroups" {
		t.Fatal("replacement poll did not skip the revoked write", got.err)
	}
	if err := b.Acknowledge(ctx, "east", Response{ID: got.request.ID, Status: 200, Body: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
