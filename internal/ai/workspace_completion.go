package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

// ErrProviderCall means the workspace provider failed or returned an unusable reply.
var ErrProviderCall = errors.New("workspace AI provider call failed")

// ErrProviderDestination means a workspace provider address is not one this installation may call.
var ErrProviderDestination = errors.New("workspace AI provider address not allowed")

// Workspace administrators select the endpoint. Check the resolved address at
// connect time too, so DNS changes cannot redirect a call into the installation.
func publicProviderAddress(_, address string, _ syscall.RawConn) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		return ErrProviderDestination
	}
	ip := addr.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("0.0.0.0/8").Contains(ip) ||
		netip.MustParsePrefix("198.18.0.0/15").Contains(ip) || netip.MustParsePrefix("240.0.0.0/4").Contains(ip) ||
		(ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip)) || netip.MustParsePrefix("2001::/32").Contains(ip) || netip.MustParsePrefix("2002::/16").Contains(ip) {
		return ErrProviderDestination
	}
	return nil
}

// maxCompletionReply bounds a provider's reply to one module completion.
const maxCompletionReply = 2 << 20

// WorkspaceCompleter runs non-streaming completions with multipart user content.
type WorkspaceCompleter struct {
	endpoint, key, model string
	client               *http.Client
}

// newProviderHTTPClient validates a workspace provider endpoint and returns a client that only
// reaches it. It returns the normalized base URL (no trailing /v1 or slash).
func newProviderHTTPClient(endpoint, key, model, trustedEndpoint string, timeout time.Duration) (*http.Client, string, error) {
	u, err := url.Parse(endpoint)
	trusted := trustedEndpoint != "" && strings.TrimRight(endpoint, "/") == strings.TrimRight(trustedEndpoint, "/")
	if err != nil {
		return nil, "", ErrProviderDestination
	}
	allowedScheme := u.Scheme == "https" || (trusted && u.Scheme == "http")
	if !allowedScheme || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || key == "" {
		return nil, "", ErrProviderDestination
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: publicProviderAddress}
	if trusted {
		// Only the operator can opt a particular self-hosted endpoint into private network access.
		dialer.Control = nil
	}
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client, strings.TrimSuffix(strings.TrimSuffix(strings.TrimRight(endpoint, "/"), "/v1"), "/"), nil
}

// NewWorkspaceCompleter returns a completer for one workspace provider entry. A missing
// model or a disallowed endpoint returns moduleapi.ErrProviderUnavailable.
func NewWorkspaceCompleter(endpoint, key, model, trustedEndpoint string) (*WorkspaceCompleter, error) {
	client, base, err := newProviderHTTPClient(endpoint, key, model, trustedEndpoint, 90*time.Second)
	if err != nil || model == "" {
		return nil, moduleapi.ErrProviderUnavailable
	}
	return &WorkspaceCompleter{base + "/v1/chat/completions", key, model, client}, nil
}

// Complete sends system and parts as one user message. It sends a UTF-8 text or JSON file
// as text, a PNG, JPEG or WebP file as image_url, and any other file as a file data URL.
func (p *WorkspaceCompleter) Complete(ctx context.Context, system string, parts []moduleapi.ContentPart) (string, error) {
	content := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		f := part.File
		if f == nil {
			content = append(content, map[string]any{"type": "text", "text": part.Text})
			continue
		}
		mt, _, err := mime.ParseMediaType(f.ContentType)
		if err != nil {
			mt = "application/octet-stream"
		}
		if (strings.HasPrefix(mt, "text/") || mt == "application/json") && utf8.Valid(f.Data) {
			content = append(content, map[string]any{"type": "text", "text": string(f.Data)})
			continue
		}
		dataURL := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(f.Data)
		if mt == "image/png" || mt == "image/jpeg" || mt == "image/webp" {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}})
		} else {
			content = append(content, map[string]any{"type": "file", "file": map[string]string{"filename": f.Name, "file_data": dataURL}})
		}
	}
	b, err := json.Marshal(map[string]any{"model": p.model, "messages": []map[string]any{
		{"role": "system", "content": system},
		{"role": "user", "content": content},
	}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(b))
	if err != nil {
		return "", ErrProviderCall
	}
	req.Header.Set("Authorization", "Bearer "+p.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return "", ErrProviderCall
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", ErrProviderCall
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCompletionReply+1))
	if err != nil || len(body) > maxCompletionReply {
		return "", ErrProviderCall
	}
	reply, err := decodeCompletion(bytes.NewReader(body))
	if err != nil || (reply.finishReason != "" && reply.finishReason != "stop") || strings.TrimSpace(reply.Content) == "" || len(reply.Content) > 1<<20 || strings.ContainsRune(reply.Content, 0) || len(reply.ToolCalls) > 0 {
		return "", ErrProviderCall
	}
	return reply.Content, nil
}
