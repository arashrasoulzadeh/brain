package plugin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const maxExternalWorkerResponseBytes = 256 * 1024

// ExternalHTTPWorkerConfig configures a credential-bound external plugin
// worker over HTTPS/mTLS using the existing Handshake and Broker contracts.
type ExternalHTTPWorkerConfig struct {
	Endpoint    string
	ProjectID   string
	Service     string
	PluginID    string
	Version     string
	Capability  string
	Protocol    int
	Secret      string
	Client      *http.Client
	Broker      *Broker
	CallTimeout time.Duration
}

// ExternalHTTPWorker implements ContractWorker for an external plugin service
// authenticated via signed handshake and single-use per-invocation credentials.
type ExternalHTTPWorker struct {
	cfg   ExternalHTTPWorkerConfig
	ready atomic.Bool
}

var _ ContractWorker = (*ExternalHTTPWorker)(nil)

func NewExternalHTTPWorker(cfg ExternalHTTPWorkerConfig) (*ExternalHTTPWorker, error) {
	if !isValidProjectID(cfg.ProjectID) || cfg.Endpoint == "" || cfg.Service == "" || cfg.PluginID == "" || cfg.Version == "" || cfg.Protocol < 1 {
		return nil, ErrInvalidWorkerRequest
	}
	if !strings.HasPrefix(cfg.Endpoint, "https://") && !strings.HasPrefix(cfg.Endpoint, "http://127.0.0.1:") && !strings.HasPrefix(cfg.Endpoint, "http://localhost:") {
		return nil, ErrInvalidWorkerRequest
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = 5 * time.Second
	}
	return &ExternalHTTPWorker{cfg: cfg}, nil
}

func (w *ExternalHTTPWorker) Start() error {
	return w.PerformHandshake(context.Background())
}

func (w *ExternalHTTPWorker) Stop() error {
	w.ready.Store(false)
	return nil
}

func (w *ExternalHTTPWorker) Ready() bool {
	return w != nil && w.ready.Load()
}

// PerformHandshake authenticates the external worker for the exact project and
// protocol before marking it ready to receive invocations.
func (w *ExternalHTTPWorker) PerformHandshake(ctx context.Context) error {
	h := Handshake{
		Protocol:  w.cfg.Protocol,
		ProjectID: w.cfg.ProjectID,
		PluginID:  w.cfg.PluginID,
		Version:   w.cfg.Version,
		ServiceID: w.cfg.Service,
	}
	if w.cfg.Secret != "" {
		message := strings.Join([]string{strconv.Itoa(h.Protocol), h.ProjectID, h.PluginID, h.Version, h.ServiceID}, "|")
		mac := hmac.New(sha256.New, []byte(w.cfg.Secret))
		_, _ = mac.Write([]byte(message))
		h.Signature = hex.EncodeToString(mac.Sum(nil))
	}
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(w.cfg.Endpoint, "/")+"/handshake", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrActorDenied
	}
	var out struct {
		Accepted bool `json:"accepted"`
		Protocol int  `json:"protocol"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out); err != nil || !out.Accepted || out.Protocol != w.cfg.Protocol {
		return ErrActorDenied
	}
	w.ready.Store(true)
	return nil
}

// Handle dispatches one project-scoped request to the external worker bound by
// a single-use invocation credential when a Broker is configured.
func (w *ExternalHTTPWorker) Handle(request WorkerRequest) WorkerResponse {
	if !w.Ready() || request.ProjectID != w.cfg.ProjectID || request.PluginID != w.cfg.PluginID ||
		request.Version != w.cfg.Version || request.Protocol != w.cfg.Protocol {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "scope_denied"}
	}
	var cred InvocationCredential
	if w.cfg.Broker != nil {
		var err error
		cred, err = w.cfg.Broker.Issue(HostCall{
			ProjectID:  request.ProjectID,
			ActorID:    request.accessPrincipal,
			PluginID:   request.PluginID,
			Version:    request.Version,
			Capability: w.cfg.Capability,
			Operation:  request.Operation,
		}, time.Now(), w.cfg.CallTimeout)
		if err != nil {
			return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "credential_denied"}
		}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "encode_failed"}
	}
	ctx, cancel := context.WithTimeout(request.executionContext(), w.cfg.CallTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(w.cfg.Endpoint, "/")+"/invoke", bytes.NewReader(body))
	if err != nil {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "transport_failed"}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Brain-Project", request.ProjectID)
	if cred.Token != "" {
		httpReq.Header.Set("X-Brain-Invocation-Credential", cred.Token)
	}
	httpResp, err := w.cfg.Client.Do(httpReq)
	if err != nil {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "transport_failed"}
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "worker_rejected"}
	}
	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, maxExternalWorkerResponseBytes+1))
	if err != nil || len(raw) > maxExternalWorkerResponseBytes {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "response_too_large"}
	}
	var resp WorkerResponse
	if json.Unmarshal(raw, &resp) != nil || resp.Protocol != request.Protocol {
		return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "invalid_response"}
	}
	if w.cfg.Broker != nil && resp.Success {
		if err := w.cfg.Broker.CommitCredential(cred, time.Now()); err != nil {
			return WorkerResponse{Protocol: request.Protocol, Success: false, ErrorCode: "commit_failed"}
		}
	}
	return resp
}
