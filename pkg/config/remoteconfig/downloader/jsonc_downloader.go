package downloader

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/ddev/ddev/pkg/util"
	"github.com/hashicorp/go-retryablehttp"
	"muzzammil.xyz/jsonc"
)

// JSONCDownloader defines the interface for downloading and unmarshaling JSONC files
type JSONCDownloader interface {
	Download(ctx context.Context, target any) error
	GetURL() string
}

// URLJSONCDownloader implements JSONCDownloader for direct URL downloads
type URLJSONCDownloader struct {
	URL string
}

// NewURLJSONCDownloader creates a new URL JSONC downloader
func NewURLJSONCDownloader(url string) JSONCDownloader {
	return &URLJSONCDownloader{
		URL: url,
	}
}

// Download downloads and unmarshals a JSONC file from a URL into the target interface
func (d *URLJSONCDownloader) Download(ctx context.Context, target any) error {
	client := util.NewRetryClient(2, 30*time.Second)
	// This can run during "ddev start", so don't wait for the server's Retry-After,
	// and don't repeat a connection failure or timeout.
	client.Backoff = retryablehttp.LinearJitterBackoff
	client.RetryWaitMax = time.Second
	checkRetry := client.CheckRetry
	client.CheckRetry = func(ctx context.Context, resp *http.Response, err error) (bool, error) {
		if err != nil {
			return false, err
		}
		return checkRetry(ctx, resp, err)
	}

	resp, err := util.GetWithRetry(ctx, client, d.URL)
	if err != nil {
		return err
	}
	defer util.CheckClose(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected HTTP status downloading %s: %s", d.URL, resp.Status)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	return jsonc.Unmarshal(b, target)
}

// GetURL returns the URL for this downloader
func (d *URLJSONCDownloader) GetURL() string {
	return d.URL
}
