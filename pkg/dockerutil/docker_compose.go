package dockerutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/ddev/ddev/pkg/globalconfig"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/util"
	"github.com/docker/cli/cli"
	"github.com/docker/cli/cli/streams"
	"github.com/docker/compose/v5/cmd/display"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/mattn/go-isatty"
	"github.com/sirupsen/logrus"
)

// LoadComposeProject loads a compose project from files using the upstream compose library.
// opts.ConfigPaths is set from files; opts.WorkingDir defaults to filepath.Dir(files[0]) if empty.
// Uses the cached singleton compose service (no stream/progress output) and its background context.
func LoadComposeProject(files []string, opts api.ProjectLoadOptions) (*types.Project, error) {
	if opts.ProjectName == "" {
		return nil, errors.New("LoadComposeProject: ProjectName must not be empty")
	}
	if opts.WorkingDir == "" && len(files) > 0 {
		opts.WorkingDir = filepath.Dir(files[0])
	}
	opts.ConfigPaths = files
	dm, err := getDockerManagerInstance()
	if err != nil {
		return nil, err
	}
	return dm.composeForLoad.LoadProject(dm.goContext, opts)
}

// CloseComposeService releases the connections a compose service opened.
// Call it, usually deferred, once done with a service from NewComposeService.
// On Docker API 1.57 and later, compose probes the engine's jobs extension
// over a private gRPC connection that only Close releases. Closing does not
// break the shared Docker API client: that Close only drops idle connections.
func CloseComposeService(svc api.Compose) {
	if c, ok := svc.(io.Closer); ok {
		_ = c.Close()
	}
}

// NewComposeService creates a compose service backed by the singleton Docker CLI.
func NewComposeService() (context.Context, api.Compose, error) {
	return NewComposeServiceWithStreams(output.UserErr.Out, output.UserErr.Out)
}

// NewComposeServiceWithStreams creates a compose service backed by the singleton Docker CLI.
func NewComposeServiceWithStreams(stdout, stderr io.Writer) (context.Context, api.Compose, error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return nil, nil, err
	}
	var ep api.EventProcessor
	switch {
	case !output.JSONOutput && isatty.IsTerminal(os.Stdout.Fd()):
		ep = display.Full(stdout, stderr, false)
	case output.JSONOutput:
		ep = display.Plain(&output.JSONProgressWriter{})
	case globalconfig.DdevVerbose:
		// Per-layer progress is opt-in through DDEV_VERBOSE, not DDEV_DEBUG,
		// because CI runs with DDEV_DEBUG and would drown in pull ticks.
		ep = display.Plain(output.UserErr.Out)
	default:
		// Non-interactive output (CI, coder.ddev.com, piped output) with display.Plain
		// echoes every layer download/extract progress tick, flooding logs with
		// hundreds of lines per image. Report only the final status of each
		// top-level resource instead.
		ep = newQuietEventProcessor(stderr)
	}
	opts := []compose.Option{
		compose.WithOutputStream(stdout),
		compose.WithErrorStream(stderr),
		compose.WithEventProcessor(ep),
	}
	svc, err := compose.NewComposeService(dm.cli, opts...)
	return dm.goContext, svc, err
}

// quietEventProcessor implements api.EventProcessor for non-interactive
// output. It drops per-layer sub-events (ParentID set) and in-progress
// states other than the start of a pull, which can take minutes. It prints
// Error/Warning at once, and collects Done states into one line per kind
// and status at the end of each operation, for example
// "Container Stopped: ddev-d11-web, ddev-d11-db".
type quietEventProcessor struct {
	out      io.Writer
	mu       sync.Mutex
	reported map[string]bool
	// pending holds Done names per "<kind> <status>" key, in arrival order.
	pending     map[string][]string
	pendingKeys []string
}

func newQuietEventProcessor(out io.Writer) *quietEventProcessor {
	return &quietEventProcessor{out: out, reported: map[string]bool{}, pending: map[string][]string{}}
}

func (q *quietEventProcessor) Start(_ context.Context, _ string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.flush()
}

func (q *quietEventProcessor) On(events ...api.Resource) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range events {
		if e.ParentID != "" {
			continue
		}
		switch {
		case e.Status == api.Working && e.Text == api.StatusPulling:
			if !q.reported[e.ID+"\x00"+e.Text] {
				q.reported[e.ID+"\x00"+e.Text] = true
				kind, name, _ := strings.Cut(e.ID, " ")
				_, _ = fmt.Fprintf(q.out, "%s %s: %s\n", kind, e.Text, name)
			}
		case e.Status == api.Done || e.Status == api.Error || e.Status == api.Warning:
			// A resource passes through several final states in one
			// operation (Created, then Started), so dedupe on both.
			if q.reported[e.ID+"\x00"+e.Text] {
				continue
			}
			q.reported[e.ID+"\x00"+e.Text] = true
			if e.Status != api.Done || e.Details != "" {
				_, _ = fmt.Fprintln(q.out, e.ID, e.Text, e.Details)
				continue
			}
			kind, name, found := strings.Cut(e.ID, " ")
			if !found {
				kind, name = "", e.ID
			}
			key := strings.TrimSpace(kind + " " + e.Text)
			if _, ok := q.pending[key]; !ok {
				q.pendingKeys = append(q.pendingKeys, key)
			}
			q.pending[key] = append(q.pending[key], name)
		}
	}
}

func (q *quietEventProcessor) Done(_ string, _ bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.flush()
}

// flush prints and clears the collected Done lines; callers hold q.mu.
func (q *quietEventProcessor) flush() {
	for _, key := range q.pendingKeys {
		names := q.pending[key]
		// Compose down stops every container, even one ddev stop already
		// stopped, so "Removed" alone covers both.
		if kind, ok := strings.CutSuffix(key, " "+api.StatusStopped); ok {
			removed := q.pending[kind+" "+api.StatusRemoved]
			names = slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(removed, n) })
		}
		if len(names) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(q.out, "%s: %s\n", key, strings.Join(names, ", "))
	}
	q.pending = map[string][]string{}
	q.pendingKeys = nil
}

// ExitCodeToError converts the (exitCode, err) return of api.Compose.Exec /
// RunOneOffContainer into a single error usable with errors.As(&cli.StatusError{}).
//
// docker/cli's container.RunExec returns cli.StatusError with StatusCode set
// but an empty Status field
// (vendor/github.com/docker/cli/cli/command/container/exec.go:215),
// so callers that print err.Error() see an empty string. This helper attaches
// a default "exit status N" message in that case while preserving any non-empty
// Status the upstream layer already provided.
func ExitCodeToError(exitCode int, err error) error {
	if exitCode == 0 {
		return err
	}
	msg := fmt.Sprintf("exit status %d", exitCode)
	if err != nil && err.Error() != "" {
		msg = err.Error()
	}
	return cli.StatusError{StatusCode: exitCode, Status: msg}
}

// CaptureOutput runs fn against a compose service whose stdout/stderr are buffered,
// returning the captured strings. Use only when output text is genuinely needed (e.g. build retry detection).
func CaptureOutput(fn func(svc api.Compose) error) (string, string, error) {
	var stdoutBuf, stderrBuf bytes.Buffer
	_, svc, err := NewComposeServiceWithStreams(&stdoutBuf, &stderrBuf)
	if err != nil {
		return "", "", err
	}
	defer CloseComposeService(svc)
	err = fn(svc)
	return cleanOutput(stdoutBuf.String()), cleanOutput(stderrBuf.String()), err
}

// cleanOutput strips ANSI escape codes and carriage-return overwrite sequences so
// captured compose output is safe to embed in log messages and errors. Each line
// is stripped on its own, so an unterminated OSC can't swallow the lines after it.
func cleanOutput(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = ansi.Strip(line)
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), "\r", "")
}

// SetExecStdin installs `in` as the stdin of the singleton DockerCli for the
// duration of one compose Exec/Run call, returning a restore closure the
// caller MUST defer.
//
// Why mutate the singleton instead of using compose.WithInputStream:
// vendor/github.com/docker/compose/v5/pkg/compose/compose.go wraps any
// caller-supplied input through a readCloserAdapter inside wrapDockerCliWithStreams
// (https://github.com/docker/compose/blob/v5.1.3/pkg/compose/compose.go#L283-L301).
// That adapter drops the underlying *os.File, so streams.In.SetRawTerminal()
// — which docker/cli's hijack setupInput needs for TTY exec — fails. The only
// way to give compose a *os.File-backed streams.In today is to set it on the
// shared DockerCli before the call. ddev's CLI is single-threaded for exec, so
// the singleton mutation is safe in practice; this function is NOT safe for
// concurrent use.
func SetExecStdin(in io.ReadCloser) (restore func(), err error) {
	dm, err := getDockerManagerInstance()
	if err != nil {
		return func() {}, err
	}
	prevIn := dm.cli.In()
	dm.cli.SetIn(streams.NewIn(in))
	return func() {
		dm.cli.SetIn(prevIn)
	}, nil
}

// CreateComposeProject creates a compose project from a YAML string.
func CreateComposeProject(yamlStr string) (*types.Project, error) {
	project, err := loader.LoadWithContext(
		context.Background(),
		types.ConfigDetails{
			ConfigFiles: []types.ConfigFile{
				{Content: []byte(yamlStr)},
			},
		},
		loader.WithProfiles([]string{`*`}),
	)
	if err != nil {
		return project, err
	}
	// Initialize Networks, Services, and Volumes to empty maps if nil
	if project.Networks == nil {
		project.Networks = types.Networks{}
	}
	if project.Services == nil {
		project.Services = types.Services{}
	}
	if project.Volumes == nil {
		project.Volumes = types.Volumes{}
	}
	// Ensure nested fields like Labels, Networks, and Environment are initialized
	for name, network := range project.Networks {
		if network.Labels == nil {
			network.Labels = types.Labels{}
		}
		project.Networks[name] = network
	}
	for name, service := range project.Services {
		if service.Networks == nil {
			service.Networks = map[string]*types.ServiceNetworkConfig{}
		}
		if service.Environment == nil {
			service.Environment = types.MappingWithEquals{}
		}
		project.Services[name] = service
	}
	return project, nil
}

// PullImages pulls each service's Image in parallel if it doesn't exist locally,
// for the service's Platform when it sets one, which also replaces a local image
// built for another platform. Other fields are ignored.
// If pullAlways is true, it will always pull.
func PullImages(images []types.ServiceConfig, pullAlways bool) error {
	if len(images) == 0 {
		return nil
	}

	// Compose pulls each image once whatever its platform, so each platform
	// gets its own pull, unpinned first, so a store that keeps one platform
	// per tag ends up with the pinned one.
	pulls := map[string]types.Services{}
	for i, image := range images {
		if image.Image == "" {
			continue
		}
		if !pullAlways {
			if imageExists, _ := ImageExistsLocallyForPlatform(image.Image, image.Platform); imageExists {
				continue
			}
		}
		if pulls[image.Platform] == nil {
			pulls[image.Platform] = types.Services{}
		}
		// The index keeps names unique where sanitizing maps two images to one.
		service := fmt.Sprintf("%s-%d", sanitizeServiceName(image.Image), i)
		pulls[image.Platform][service] = types.ServiceConfig{
			Image:    image.Image,
			Platform: image.Platform,
		}
		util.Debug(`Pulling image for %s %s ("%s" service)`, image.Image, image.Platform, service)
	}

	if len(pulls) == 0 {
		util.Verbose("All images already exist locally, no pull needed")
		return nil
	}

	pullCtx, pullSvc, pullErr := NewComposeService()
	if pullErr != nil {
		return pullErr
	}
	defer CloseComposeService(pullSvc)
	for _, platform := range slices.Sorted(maps.Keys(pulls)) {
		// Build a minimal project directly without a YAML round-trip.
		project := &types.Project{Name: "compose-yaml-pull", Services: pulls[platform]}
		if err := pullSvc.Pull(pullCtx, project, api.PullOptions{}); err != nil {
			return err
		}
	}
	return nil
}

// Pull pulls image if it doesn't exist locally.
func Pull(image string) error {
	return PullImages([]types.ServiceConfig{{Image: image}}, false)
}

// sanitizeServiceName sanitizes a string to be a valid Docker Compose service name
// by replacing any characters that don't match [a-zA-Z0-9._-] with hyphens.
// See https://github.com/compose-spec/compose-go/blob/main/schema/compose-spec.json for allowed pattern.
func sanitizeServiceName(input string) string {
	if input == "" {
		return ""
	}

	invalidChars := regexp.MustCompile(`[^a-zA-Z0-9._-]`)
	sanitized := invalidChars.ReplaceAllString(input, "-")

	multipleHyphens := regexp.MustCompile(`-+`)
	sanitized = multipleHyphens.ReplaceAllString(sanitized, "-")

	sanitized = strings.Trim(sanitized, "-")

	return sanitized
}

// suppressedLogrusMessages are substrings that, when matched against a logrus
// entry's Message, cause the entry to be silently dropped at format time. Used
// to silence known-harmless compose noise: the project-level "Warning: No
// resource found to remove" from compose Down, and "No services to build" from
// compose Build, which `ddev restart -s` hits for services without `build:`.
var suppressedLogrusMessages = []string{
	"No resource found to remove",
	"No services to build",
}

// onceLogrusMessage repeats for every read of an env file with an unset ${VAR}.
const onceLogrusMessage = "variable is not set. Defaulting to a blank string."

// suppressLogrusFormatter wraps an underlying logrus.Formatter and returns
// (nil, nil) for entries whose Message matches a suppressedLogrusMessages
// substring. Returning empty bytes makes logrus's downstream Out.Write a
// no-op, suppressing the entry without touching the output writer or the log
// level. Non-matching entries are formatted by the underlying formatter.
//
// Installed once at package init via setupLogrusSuppression so we don't
// mutate global state per call. Compose hardwires logrus.StandardLogger,
// so a global filter is the only knob available; making it permanent
// removes the per-call SetOutput race the previous implementation had.
type suppressLogrusFormatter struct {
	underlying logrus.Formatter
	suppress   []string
	printed    sync.Map
}

func (f *suppressLogrusFormatter) Format(entry *logrus.Entry) ([]byte, error) {
	for _, s := range f.suppress {
		if strings.Contains(entry.Message, s) {
			return nil, nil
		}
	}
	if strings.Contains(entry.Message, onceLogrusMessage) {
		if _, printed := f.printed.LoadOrStore(entry.Message, true); printed {
			return nil, nil
		}
	}
	return f.underlying.Format(entry)
}

// setupLogrusSuppression installs a suppressLogrusFormatter on the given
// logger if one is not already installed. Idempotent; safe to call multiple
// times.
func setupLogrusSuppression(logger *logrus.Logger) {
	if _, alreadyWrapped := logger.Formatter.(*suppressLogrusFormatter); alreadyWrapped {
		return
	}
	logger.SetFormatter(&suppressLogrusFormatter{
		underlying: logger.Formatter,
		suppress:   suppressedLogrusMessages,
	})
}

func init() {
	setupLogrusSuppression(logrus.StandardLogger())
}
