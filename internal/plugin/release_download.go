package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// errArchiveDownload is returned when a release archive cannot be fetched within policy.
var errArchiveDownload = errors.New("release archive download failed")

const (
	// releaseDownloadTimeout bounds one archive download, including redirects and the body read.
	releaseDownloadTimeout = 2 * time.Minute
	// maxReleaseArchiveBytes caps a release archive; larger assets are rejected, not truncated.
	maxReleaseArchiveBytes = 64 << 20
	maxReleaseRedirects    = 5
)

// releaseRedirectHosts are the only hosts a release asset may redirect to (GitHub/GitLab CDNs).
var releaseRedirectHosts = map[string]bool{
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"gitlab.com":                           true,
}

func newReleaseDownloadClient() *http.Client {
	return &http.Client{Timeout: releaseDownloadTimeout, CheckRedirect: checkReleaseRedirect}
}

// checkReleaseRedirect allows only bounded https hops to allowlisted release hosts.
func checkReleaseRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxReleaseRedirects {
		return fmt.Errorf("%w: too many redirects", errArchiveDownload)
	}
	if req.URL.Scheme != "https" || !releaseRedirectHosts[strings.ToLower(req.URL.Hostname())] {
		return fmt.Errorf("%w: redirect to %q not allowed", errArchiveDownload, req.URL.Host)
	}
	return nil
}

// downloadReleaseArchive fetches a policy-valid artifact URL and returns at most maxBytes of body.
func downloadReleaseArchive(ctx context.Context, client *http.Client, rawURL string, maxBytes int64) ([]byte, error) {
	if client == nil {
		client = newReleaseDownloadClient()
	} else {
		copy := *client
		copy.CheckRedirect = checkReleaseRedirect
		if copy.Timeout == 0 || copy.Timeout > releaseDownloadTimeout {
			copy.Timeout = releaseDownloadTimeout
		}
		client = &copy
	}
	if err := validateArtifactURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errArchiveDownload, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errArchiveDownload, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", errArchiveDownload, resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("%w: archive exceeds %d bytes", errArchiveDownload, maxBytes)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errArchiveDownload, err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("%w: archive exceeds %d bytes", errArchiveDownload, maxBytes)
	}
	return body, nil
}
