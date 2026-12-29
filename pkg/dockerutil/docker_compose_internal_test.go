package dockerutil

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/docker/compose/v5/cmd/display"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

// TestSanitizeServiceNameEdges covers empty input, leading/trailing hyphens, runs of separators.
func TestSanitizeServiceNameEdges(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", ""},
		{"simple", "simple"},
		{"hello/world", "hello-world"},
		{"---leading", "leading"},
		{"trailing---", "trailing"},
		{"a///b", "a-b"},
		{"docker.io/library/alpine:3.18", "docker.io-library-alpine-3.18"},
		{"_underscore_", "_underscore_"},
	}
	for _, tt := range tests {
		got := sanitizeServiceName(tt.input)
		require.Equal(t, tt.want, got, "input=%q", tt.input)
	}
}

// TestSanitizeServiceNameCollisionMatrix pins inputs that DO collide vs
// inputs that look similar but DO NOT, so PullImages's "skip on collision"
// fallback in docker_compose.go is exercised against a known-stable set.
//
// The collision pairs document a real footgun: `a/b/c` and `a-b-c` collapse
// to the same sanitized form. DDEV's image set keeps registry+tag distinct
// per image, so collisions don't occur in practice — but a future addition
// could regress this silently. If this test starts failing, audit the new
// image set rather than relaxing the assertion.
func TestSanitizeServiceNameCollisionMatrix(t *testing.T) {
	colliding := []struct {
		a, b string
	}{
		{"a/b/c", "a-b-c"},
		{"docker.io/library/alpine", "docker.io-library-alpine"},
		{"foo:bar", "foo-bar"},
		{"foo bar", "foo-bar"},
	}
	for _, c := range colliding {
		require.Equal(t, sanitizeServiceName(c.a), sanitizeServiceName(c.b),
			"expected %q and %q to collide", c.a, c.b)
	}

	distinct := []struct {
		a, b string
	}{
		// Different tags must remain distinct (DDEV relies on this).
		{"docker.io/library/alpine:3.18", "docker.io/library/alpine:3.19"},
		// Different repositories on the same registry remain distinct.
		{"docker.io/library/alpine", "docker.io/library/busybox"},
		// Different registries remain distinct.
		{"ghcr.io/foo/bar", "docker.io/foo/bar"},
	}
	for _, d := range distinct {
		require.NotEqual(t, sanitizeServiceName(d.a), sanitizeServiceName(d.b),
			"expected %q and %q to remain distinct after sanitization", d.a, d.b)
	}
}

// TestProgressOptsPlainWriterRouting verifies that display.ModePlain routes
// EventProcessor output to a buffer wired through progressOpts.
//
// We exercise display.Plain directly with a known buffer and feed it a
// resource event; this is the same construction path progressOpts takes.
// Failure here would indicate that compose's display.Plain has changed
// behavior and DDEV's progress output is no longer reaching its expected
// destination.
func TestProgressOptsPlainWriterRouting(t *testing.T) {
	var buf bytes.Buffer

	ep := display.Plain(&buf)
	require.NotNil(t, ep)

	ep.On(api.Resource{
		ID:     "ddev-progress-routing-test",
		Status: api.Working,
		Text:   "routing-check",
	})

	require.Contains(t, buf.String(), "routing-check",
		"display.Plain must write events to the writer it was constructed with")
}

// TestQuietEventProcessorSuppressesSubEvents verifies that quietEventProcessor
// drops per-layer sub-events (ParentID set), reports the start of a pull
// once, and reports a resource's final Done/Error/Warning status once.
func TestQuietEventProcessorSuppressesSubEvents(t *testing.T) {
	var buf bytes.Buffer
	ep := newQuietEventProcessor(&buf)

	ep.Start(t.Context(), "pull")
	ep.On(
		// Sub-event (layer download progress) must be dropped entirely.
		api.Resource{ID: "sha256:layer", ParentID: "Image ddev/ddev-webserver:latest", Status: api.Working, Text: "Downloading", Details: "45%"},
		// The start of a pull is reported at once, and only once.
		api.Resource{ID: "Image ddev/ddev-webserver:latest", Status: api.Working, Text: "Pulling"},
		api.Resource{ID: "Image ddev/ddev-webserver:latest", Status: api.Working, Text: "Pulling"},
		// Other in-progress top-level events are dropped.
		api.Resource{ID: "Container ddev-p-web", Status: api.Working, Text: "Creating"},
		// Final top-level event must be reported.
		api.Resource{ID: "Image ddev/ddev-webserver:latest", Status: api.Done, Text: "Pulled"},
		// A repeat of the same final event must not be reported twice.
		api.Resource{ID: "Image ddev/ddev-webserver:latest", Status: api.Done, Text: "Pulled"},
		// A different top-level resource erroring out must be reported.
		api.Resource{ID: "Image ddev/ddev-dbserver:latest", Status: api.Error, Text: "Error", Details: "pull access denied"},
	)
	// Pulls and errors are printed before the operation ends.
	require.Contains(t, buf.String(), "Image Pulling: ddev/ddev-webserver:latest\n")
	require.Contains(t, buf.String(), "Image ddev/ddev-dbserver:latest Error pull access denied")
	ep.Done("pull", false)

	out := buf.String()
	require.NotContains(t, out, "Downloading", "layer sub-events must be suppressed")
	require.NotContains(t, out, "Creating", "in-progress top-level events must be suppressed")
	require.Equal(t, 2, strings.Count(out, "ddev/ddev-webserver:latest"),
		"expected one Pulling and one Pulled line for the webserver image")
	require.Contains(t, out, "Image Pulled: ddev/ddev-webserver:latest\n")
}

// TestQuietEventProcessorConsolidates verifies that Done states of the same
// kind and status are reported as one line when the operation ends, and that
// a resource moving through several final states reports each of them.
func TestQuietEventProcessorConsolidates(t *testing.T) {
	var buf bytes.Buffer
	ep := newQuietEventProcessor(&buf)

	ep.Start(t.Context(), "stop")
	ep.On(
		api.Resource{ID: "Container ddev-p-web", Status: api.Working, Text: "Stopping"},
		api.Resource{ID: "Container ddev-p-db", Status: api.Working, Text: "Stopping"},
		api.Resource{ID: "Container ddev-p-db", Status: api.Done, Text: "Stopped"},
		api.Resource{ID: "Container ddev-p-web", Status: api.Done, Text: "Stopped"},
	)
	require.Empty(t, buf.String(), "Done states must wait for the end of the operation")
	ep.Done("stop", false)
	require.Equal(t, "Container Stopped: ddev-p-db, ddev-p-web\n", buf.String())

	buf.Reset()
	ep = newQuietEventProcessor(&buf)
	ep.Start(t.Context(), "down")
	ep.On(
		api.Resource{ID: "Container ddev-p-db", Status: api.Done, Text: "Stopped"},
		api.Resource{ID: "Container ddev-p-web", Status: api.Done, Text: "Stopped"},
		api.Resource{ID: "Container ddev-p-other", Status: api.Done, Text: "Stopped"},
		api.Resource{ID: "Container ddev-p-db", Status: api.Done, Text: "Removed"},
		api.Resource{ID: "Container ddev-p-web", Status: api.Done, Text: "Removed"},
		api.Resource{ID: "Network ddev-p_default", Status: api.Done, Text: "Removed"},
	)
	ep.Done("down", false)

	require.Equal(t,
		"Container Stopped: ddev-p-other\n"+
			"Container Removed: ddev-p-db, ddev-p-web\n"+
			"Network Removed: ddev-p_default\n",
		buf.String())
}

// TestSuppressLogrusFormatterDirect exercises the formatter installed at
// package init by feeding it entries directly. This is the deterministic
// counterpart to TestSuppressedLogrusNoise (which goes through the global
// logger) and is robust against parallel tests touching logrus.
func TestSuppressLogrusFormatterDirect(t *testing.T) {
	f, ok := logrus.StandardLogger().Formatter.(*suppressLogrusFormatter)
	require.True(t, ok, "package init must install suppressLogrusFormatter on logrus.StandardLogger")

	// Matching message: nil bytes, no error.
	out, err := f.Format(&logrus.Entry{Message: "Warning: No resource found to remove for project \"foo\"."})
	require.NoError(t, err)
	require.Empty(t, out)

	// Matching substring at any position is suppressed.
	out, err = f.Format(&logrus.Entry{Message: "prefix No resource found to remove suffix"})
	require.NoError(t, err)
	require.Empty(t, out)

	out, err = f.Format(&logrus.Entry{Message: "No services to build"})
	require.NoError(t, err)
	require.Empty(t, out)

	// Non-matching message: underlying formatter runs and produces output.
	out, err = f.Format(&logrus.Entry{
		Message: "real warning",
		Level:   logrus.WarnLevel,
		Time:    time.Unix(0, 0),
	})
	require.NoError(t, err)
	require.NotEmpty(t, out)
	require.Contains(t, string(out), "real warning")
}

// TestOnceLogrusMessage tests that a warning prints once for each unset variable
func TestOnceLogrusMessage(t *testing.T) {
	logger := logrus.New()
	setupLogrusSuppression(logger)
	printed := func(name string) string {
		out, err := logger.Formatter.Format(&logrus.Entry{
			Message: `The "` + name + `" variable is not set. Defaulting to a blank string.`,
			Level:   logrus.WarnLevel,
		})
		require.NoError(t, err)
		return string(out)
	}
	require.Contains(t, printed("ONCE_A"), "ONCE_A")
	require.Empty(t, printed("ONCE_A"))
	require.Contains(t, printed("ONCE_B"), "ONCE_B")
}

// TestSetupLogrusSuppressionIdempotent verifies that calling setupLogrusSuppression
// twice does not stack wrappers — a real concern if init runs more than once
// (e.g. via test reordering) or if a future caller invokes it explicitly.
func TestSetupLogrusSuppressionIdempotent(t *testing.T) {
	logger := logrus.New()
	originalFormatter := logger.Formatter

	setupLogrusSuppression(logger)
	first, ok := logger.Formatter.(*suppressLogrusFormatter)
	require.True(t, ok)
	require.Same(t, originalFormatter, first.underlying,
		"first install must wrap the original formatter")

	setupLogrusSuppression(logger)
	second, ok := logger.Formatter.(*suppressLogrusFormatter)
	require.True(t, ok)
	require.Same(t, first, second,
		"second install must be a no-op; otherwise we'd double-wrap and lose the original formatter")
}

func TestCleanOutput(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"array[0] = 1\n", "array[0] = 1\n"},
		{"\x1b[32mInstalling\x1b[39m\r\n", "Installing\n"},
		{"\x1b[?25lHidden\x1b[?25h", "Hidden"},
		{"\x1b7Saved\x1b8", "Saved"},
		{"\x1b]7501;state=working:app=composer\x1b\\\x1b[32mNo lock\x1b[39m", "No lock"},
		{"\x1b]0;title\x07done", "done"},
		{"\x1b]8;;https://ddev.com\x1b\\DDEV\x1b]8;;\x1b\\", "DDEV"},
		{"done\x1b]7501;state=done:app=composer", "done"},
		{"\x1b]0;title\x1b[0mafter", "after"},
		{"\x1b]0;cut off\nnext line", "\nnext line"},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, cleanOutput(tt.input), "input=%q", tt.input)
	}
}
