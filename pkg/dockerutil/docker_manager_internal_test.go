package dockerutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestFetchServerVersionAndInfo(t *testing.T) {
	t.Run("unpinned negotiates once and runs version and info concurrently", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "")
		var pings, versions, infos atomic.Int32
		bothArrived := make(chan struct{})
		var inFlight atomic.Int32
		waitBoth := func() bool {
			if inFlight.Add(1) == 2 {
				close(bothArrived)
				return true
			}
			select {
			case <-bothArrived:
				return true
			case <-time.After(2 * time.Second):
				return false
			}
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/_ping"):
				pings.Add(1)
				w.Header().Set("API-Version", "1.52")
				w.WriteHeader(http.StatusOK)
			case strings.HasSuffix(r.URL.Path, "/version"):
				versions.Add(1)
				if !waitBoth() {
					http.Error(w, "requests were not concurrent", http.StatusRequestTimeout)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"Version":"29.10.2","ApiVersion":"1.52"}`))
			case strings.HasSuffix(r.URL.Path, "/info"):
				infos.Add(1)
				if !waitBoth() {
					http.Error(w, "requests were not concurrent", http.StatusRequestTimeout)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ServerVersion":"29.10.2"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		apiClient, err := client.New(client.WithHost(srv.URL), client.WithAPIVersionFromEnv())
		require.NoError(t, err)
		defer apiClient.Close()

		ver, info, err := fetchServerVersionAndInfo(context.Background(), apiClient, srv.URL)
		require.NoError(t, err)
		require.Equal(t, "29.10.2", ver.Version)
		require.Equal(t, "29.10.2", info.ServerVersion)
		require.Equal(t, int32(1), pings.Load())
		require.Equal(t, int32(1), versions.Load())
		require.Equal(t, int32(1), infos.Load())
	})

	t.Run("pinned DOCKER_API_VERSION skips ping", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "1.52")
		var pings, versions, infos atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/_ping"):
				pings.Add(1)
				w.WriteHeader(http.StatusOK)
			case strings.HasSuffix(r.URL.Path, "/version"):
				versions.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"Version":"29.10.2"}`))
			case strings.HasSuffix(r.URL.Path, "/info"):
				infos.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ServerVersion":"29.10.2"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		apiClient, err := client.New(client.WithHost(srv.URL), client.WithAPIVersionFromEnv())
		require.NoError(t, err)
		defer apiClient.Close()

		_, _, err = fetchServerVersionAndInfo(context.Background(), apiClient, srv.URL)
		require.NoError(t, err)
		require.Equal(t, int32(0), pings.Load())
		require.Equal(t, int32(1), versions.Load())
		require.Equal(t, int32(1), infos.Load())
	})

	t.Run("ssh host stays sequential", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "1.52")
		var active, maxActive atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer active.Add(-1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}))
		defer srv.Close()

		apiClient, err := client.New(client.WithHost(srv.URL), client.WithAPIVersionFromEnv())
		require.NoError(t, err)
		defer apiClient.Close()

		_, _, err = fetchServerVersionAndInfo(context.Background(), apiClient, "ssh://user@example.com")
		require.NoError(t, err)
		require.Equal(t, int32(1), maxActive.Load())
	})

	t.Run("version error cancels stalled info request", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "")
		infoStarted := make(chan struct{})
		infoCanceled := make(chan struct{})
		releaseInfo := make(chan struct{})

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/_ping"):
				w.Header().Set("API-Version", "1.52")
				w.WriteHeader(http.StatusOK)
			case strings.HasSuffix(r.URL.Path, "/version"):
				select {
				case <-infoStarted:
				case <-time.After(2 * time.Second):
				}
				http.Error(w, "version boom", http.StatusInternalServerError)
			case strings.HasSuffix(r.URL.Path, "/info"):
				close(infoStarted)
				select {
				case <-r.Context().Done():
					close(infoCanceled)
				case <-releaseInfo:
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()
		defer close(releaseInfo)

		apiClient, err := client.New(client.WithHost(srv.URL), client.WithAPIVersionFromEnv())
		require.NoError(t, err)
		defer apiClient.Close()

		done := make(chan error, 1)
		go func() {
			_, _, fetchErr := fetchServerVersionAndInfo(context.Background(), apiClient, srv.URL)
			done <- fetchErr
		}()

		select {
		case err = <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("fetchServerVersionAndInfo blocked on stalled /info after /version error")
		}
		require.ErrorContains(t, err, "version boom")

		select {
		case <-infoCanceled:
		case <-time.After(2 * time.Second):
			t.Fatal("expected /info request to be canceled after /version error")
		}
	})

	t.Run("ping connection failure returns without fallback", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "")
		var dials atomic.Int32

		apiClient, err := client.New(
			client.WithHost("tcp://127.0.0.1:1"),
			client.WithDialContext(func(context.Context, string, string) (net.Conn, error) {
				dials.Add(1)
				return nil, errors.New("connection refused")
			}),
			client.WithAPIVersionFromEnv(),
		)
		require.NoError(t, err)
		defer apiClient.Close()

		_, _, err = fetchServerVersionAndInfo(context.Background(), apiClient, "tcp://127.0.0.1:1")
		require.Error(t, err)
		require.True(t, client.IsErrConnectionFailed(err))
		// Ping tries HEAD then GET; sequential fallback would add 3 more dials.
		require.Equal(t, int32(2), dials.Load())
	})

	t.Run("ping dial timeout returns without fallback", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "")
		var dials atomic.Int32

		apiClient, err := client.New(
			client.WithHost("tcp://127.0.0.1:1"),
			client.WithDialContext(func(context.Context, string, string) (net.Conn, error) {
				dials.Add(1)
				return nil, context.DeadlineExceeded
			}),
			client.WithAPIVersionFromEnv(),
		)
		require.NoError(t, err)
		defer apiClient.Close()

		_, _, err = fetchServerVersionAndInfo(context.Background(), apiClient, "tcp://127.0.0.1:1")
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, int32(2), dials.Load())
	})

	t.Run("ping HTTP error falls back to sequential", func(t *testing.T) {
		t.Setenv(client.EnvOverrideAPIVersion, "")
		var versions, infos atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/_ping"):
				http.Error(w, "forbidden", http.StatusForbidden)
			case strings.HasSuffix(r.URL.Path, "/version"):
				versions.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"Version":"29.10.2"}`))
			case strings.HasSuffix(r.URL.Path, "/info"):
				infos.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ServerVersion":"29.10.2"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		apiClient, err := client.New(client.WithHost(srv.URL), client.WithAPIVersionFromEnv())
		require.NoError(t, err)
		defer apiClient.Close()

		ver, info, err := fetchServerVersionAndInfo(context.Background(), apiClient, srv.URL)
		require.NoError(t, err)
		require.Equal(t, "29.10.2", ver.Version)
		require.Equal(t, "29.10.2", info.ServerVersion)
		require.Equal(t, int32(1), versions.Load())
		require.Equal(t, int32(1), infos.Load())
	})
}
