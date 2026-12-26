package downloader_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ddev/ddev/pkg/config/remoteconfig/downloader"
	"github.com/stretchr/testify/require"
)

// TestURLJSONCDownloader checks how the downloader handles error responses.
func TestURLJSONCDownloader(t *testing.T) {
	const success = `{"name": "ddev"} // comment`
	tests := []struct {
		name     string
		statuses []int
		wantErr  string
	}{
		{"success", []int{http.StatusOK}, ""},
		{"rate limited once", []int{http.StatusTooManyRequests, http.StatusOK}, ""},
		{"rate limited", []int{http.StatusTooManyRequests, http.StatusTooManyRequests, http.StatusTooManyRequests}, "429 Too Many Requests"},
		{"not found", []int{http.StatusNotFound}, "404 Not Found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attempts := 0
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				status := tt.statuses[min(attempts, len(tt.statuses)-1)]
				attempts++
				// A long Retry-After must not hold up the caller
				w.Header().Set("Retry-After", "3600")
				w.WriteHeader(status)
				if status == http.StatusOK {
					_, _ = w.Write([]byte(success))
				} else {
					_, _ = w.Write([]byte("<html>error</html>"))
				}
			}))
			t.Cleanup(ts.Close)

			var target struct{ Name string }
			err := downloader.NewURLJSONCDownloader(ts.URL).Download(context.Background(), &target)
			require.Equal(t, len(tt.statuses), attempts)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "ddev", target.Name)
		})
	}
}
