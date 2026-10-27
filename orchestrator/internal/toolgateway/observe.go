package toolgateway

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/nativeapp"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Service) Test(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef, name string) ([]api.GatewayTool, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	g, role, err := s.Read(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if err = owner(role); err != nil {
		return nil, err
	}
	found := false
	for _, t := range g.Targets {
		if t.Name == name {
			found = true
			if !s.allowedTarget(t) {
				return nil, failure(409, "INVALID_TARGET", "Tool source origin is not approved for this installation")
			}
			if t.Credential != nil {
				if _, err = s.secret(ctx, g, t.Credential); err != nil {
					return nil, err
				}
			}
		}
	}
	if !found {
		return nil, failure(404, "TARGET_NOT_FOUND", "Tool source not found")
	}
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	var resp *http.Response
	for {
		req, e := http.NewRequestWithContext(ctx, "POST", privateURL(s.Config.DataURL, "/_agentrally/discover/"+g.ID+"/"+name), bytes.NewReader(body))
		if e != nil {
			return nil, e
		}
		req.Header.Set("Authorization", "Bearer "+s.Config.ControlToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err = s.Client.Do(req)
		if err != nil {
			return nil, failure(503, "GATEWAY_UNAVAILABLE", "Tool gateway connection unavailable")
		}
		if resp.StatusCode != 403 && resp.StatusCode != 404 && resp.StatusCode != 409 {
			break
		}
		resp.Body.Close()
		select {
		case <-ctx.Done():
			return nil, failure(503, "GATEWAY_SYNC_PENDING", "Gateway configuration is syncing; retry shortly")
		case <-time.After(250 * time.Millisecond):
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, failure(503, "TARGET_UNAVAILABLE", "Tool source unavailable or configuration is still syncing; retry the connection test")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return nil, failure(502, "INVALID_TOOL_RESPONSE", "Tool discovery response exceeded its limit")
	}
	var envelope struct {
		Result struct {
			Tools []api.GatewayTool `json:"tools"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 4096), 1<<20)
		data = nil
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "data: ") {
				data = append(data, scanner.Bytes()[6:]...)
				data = append(data, '\n')
			}
		}
	}
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Error) > 0 {
		return nil, failure(502, "INVALID_TOOL_RESPONSE", "Tool discovery failed")
	}
	out := []api.GatewayTool{}
	for _, tool := range envelope.Result.Tools {
		tool.Name = strings.TrimPrefix(tool.Name, name+"_")
		if len(tool.Name) > 64 || len(tool.Description) > 4096 {
			continue
		}
		out = append(out, tool)
		if len(out) >= 256 {
			break
		}
	}
	return out, nil
}

func (s *Service) Metrics(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef) (api.ToolGatewayMetrics, error) {
	out := api.ToolGatewayMetrics{CheckedAt: time.Now().UTC()}
	if err := s.available(); err != nil {
		return out, err
	}
	g, _, err := s.Read(ctx, p, ref)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", privateURL(s.Config.AdminURL, "/metrics"), nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("X-AgentRally-Gateway-Control", s.Config.ControlToken)
	resp, err := s.Client.Do(req)
	if err != nil {
		return out, failure(503, "GATEWAY_UNAVAILABLE", "Tool gateway metrics unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, failure(503, "GATEWAY_UNAVAILABLE", "Tool gateway metrics unavailable")
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 8<<20))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	match := `route="default/agentrally-` + g.ID + `"`
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, match) {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 2 {
			continue
		}
		value, e := strconv.ParseFloat(parts[1], 64)
		if e != nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "agentgateway_requests_total{"):
			out.Requests += value
			if strings.Contains(line, `status="4`) || strings.Contains(line, `status="5`) {
				out.HTTPErrors += value
			}
		case strings.HasPrefix(line, "agentgateway_mcp_requests_total{") && strings.Contains(line, `method="tools/call"`):
			out.ToolCalls += value
		case strings.HasPrefix(line, "agentgateway_request_duration_seconds_sum{"):
			out.Duration += value
		}
	}
	if err = scanner.Err(); err != nil {
		return out, errors.New("invalid gateway metrics response")
	}
	return out, nil
}
