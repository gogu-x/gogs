package platformrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func (a *PfRpc) ensureToken(ctx context.Context, forceRefresh bool) (string, error) {
	if !forceRefresh {
		a.mu.RLock()
		tok, exp := a.projectToken, a.tokenExpiry
		a.mu.RUnlock()
		if tok != "" && time.Now().Add(time.Minute).Before(exp) {
			return tok, nil
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if !forceRefresh && a.projectToken != "" && time.Now().Add(time.Minute).Before(a.tokenExpiry) {
		return a.projectToken, nil
	}

	scope := a.scope
	if scope == "" {
		scope = "gs"
	}
	payload, _ := json.Marshal(HandshakeReq{
		ProjectID: a.projectID, AppKey: a.appKey, AppSecret: a.appSecret, Scope: scope,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/api/v1/project/handshake", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("platform handshake HTTP %d: %s", resp.StatusCode, string(data))
	}
	var out HandshakeAck
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("platform handshake invalid response: %s", string(data))
	}
	ttl := time.Duration(out.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	a.projectToken = out.Token
	a.tokenExpiry = time.Now().Add(ttl)
	return a.projectToken, nil
}

func (a *PfRpc) doJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	var bodyBytes []byte
	var err error
	if reqBody != nil {
		bodyBytes, err = json.Marshal(reqBody)
		if err != nil {
			return err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := a.ensureToken(ctx, attempt == 1)
		if err != nil {
			return err
		}
		httpReq, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bytes.NewReader(bodyBytes))
		if err != nil {
			return err
		}
		httpReq.Header.Set("Authorization", "Bearer "+tok)
		if reqBody != nil {
			httpReq.Header.Set("Content-Type", "application/json")
		}
		resp, err := a.client.Do(httpReq)
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if a.scope == "gmt" && resp.StatusCode != http.StatusOK {
			return fmt.Errorf("platform GMT HTTP %d", resp.StatusCode)
		}
		if resp.StatusCode >= 500 {
			return fmt.Errorf("platform HTTP %d: %s", resp.StatusCode, string(data))
		}
		if out != nil && len(bytes.TrimSpace(data)) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("platform HTTP unauthorized after token refresh")
}
