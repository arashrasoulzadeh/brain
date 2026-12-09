package router

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RemoteClient implements Dispatcher over HTTP against a running Brain server's
// unified router endpoints (/_system/router/* and /{project}/router/*).
// Both CLI and MCP can use RemoteClient interchangeably with an in-process *Router.
type RemoteClient struct {
	BaseURL string
	HTTP    *http.Client
}

var _ Dispatcher = (*RemoteClient)(nil)

func NewRemoteClient(baseURL string, client *http.Client) (*RemoteClient, error) {
	baseURL = strings.TrimSpace(baseURL)
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(baseURL, "#") {
		return nil, newError(http.StatusBadRequest, "bad_request", "invalid remote server URL")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &RemoteClient{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: client}, nil
}

func (c *RemoteClient) applyAuthHeader(req *http.Request, auth Auth) {
	if auth.OperatorToken != "" {
		req.Header.Set("Authorization", "Bearer "+auth.OperatorToken)
	} else if auth.UserToken != "" {
		req.Header.Set("Authorization", "Bearer "+auth.UserToken)
	}
}

func (c *RemoteClient) endpoint(scope Scope, projectID, suffix string) (string, error) {
	if scope == ScopeSystem {
		return c.BaseURL + "/_system/router/" + suffix, nil
	}
	if scope != ScopeProject {
		return "", newError(http.StatusBadRequest, "bad_request", "invalid router scope")
	}
	if projectID == "" {
		return "", newError(http.StatusBadRequest, "bad_request", "project_id required for project scope")
	}
	return c.BaseURL + "/" + url.PathEscape(projectID) + "/router/" + suffix, nil
}

func (c *RemoteClient) ListOperations(ctx context.Context, scope Scope, projectID string, auth Auth) ([]Operation, error) {
	target, err := c.endpoint(scope, projectID, "operations")
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	c.applyAuthHeader(httpReq, auth)
	httpResp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, newError(http.StatusBadGateway, "bad_gateway", err.Error())
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, maxRouterInputBytes+1))
	if err != nil || len(body) > maxRouterInputBytes {
		return nil, newError(http.StatusBadGateway, "bad_gateway", "remote response unavailable")
	}
	if httpResp.StatusCode >= http.StatusBadRequest {
		return nil, decodeRemoteError(httpResp.StatusCode, body)
	}
	var ops []Operation
	if err := json.Unmarshal(body, &ops); err != nil {
		return nil, newError(http.StatusBadGateway, "bad_gateway", "invalid operations response")
	}
	return ops, nil
}

type remoteDispatchPayload struct {
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input,omitempty"`
	Confirmed bool            `json:"confirmed,omitempty"`
}

func (c *RemoteClient) Execute(ctx context.Context, req Request) (Response, error) {
	scope := req.Scope
	if scope == "" {
		if req.ProjectID != "" {
			scope = ScopeProject
		} else {
			scope = ScopeSystem
		}
	}
	target, err := c.endpoint(scope, req.ProjectID, "dispatch")
	if err != nil {
		return Response{}, err
	}
	encoded, err := json.Marshal(remoteDispatchPayload{
		Operation: req.Operation,
		Input:     req.Input,
		Confirmed: req.Confirmed,
	})
	if err != nil {
		return Response{}, newError(http.StatusBadRequest, "bad_request", "invalid request payload")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(encoded))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.Surface != "" {
		httpReq.Header.Set("X-Brain-Surface", req.Surface)
	}
	c.applyAuthHeader(httpReq, req.Auth)
	httpResp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return Response{}, newError(http.StatusBadGateway, "bad_gateway", err.Error())
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(httpResp.Body, maxRouterInputBytes+1))
	if err != nil || len(body) > maxRouterInputBytes {
		return Response{}, newError(http.StatusBadGateway, "bad_gateway", "remote response unavailable")
	}
	if httpResp.StatusCode >= http.StatusBadRequest {
		return Response{}, decodeRemoteError(httpResp.StatusCode, body)
	}
	if httpResp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(body)) == 0 {
		return Response{NoContent: true}, nil
	}
	if !json.Valid(body) {
		return Response{}, newError(http.StatusBadGateway, "bad_gateway", "invalid dispatch response")
	}
	return Response{RawJSON: body}, nil
}

func decodeRemoteError(status int, body []byte) *Error {
	var env struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &env) == nil && env.Message != "" {
		code := env.Code
		if code == "" {
			code = strings.ToLower(strings.ReplaceAll(formatStatusText(status), " ", "_"))
		}
		return newError(status, code, env.Message)
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = formatStatusText(status)
	}
	return newError(status, strings.ToLower(strings.ReplaceAll(formatStatusText(status), " ", "_")), msg)
}
