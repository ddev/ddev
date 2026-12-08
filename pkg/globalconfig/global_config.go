package globalconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	configTypes "github.com/ddev/ddev/pkg/config/types"
	"github.com/ddev/ddev/pkg/globalconfig/types"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/output"
	"github.com/ddev/ddev/pkg/settings"
	"github.com/gofrs/flock"
	"go.yaml.in/yaml/v4"
)

// DdevGlobalConfigName is the name of the global config file.
const DdevGlobalConfigName = "global_config.yaml"

// DdevProjectListFileName is the name of the global projects file.
const DdevProjectListFileName = "project_list.yaml"

var (
	// DdevGlobalConfig is the currently active global configuration struct
	DdevGlobalConfig GlobalConfig
	// DdevProjectList is the list of all existing DDEV projects
	DdevProjectList map[string]*ProjectInfo
)

type ProjectInfo struct {
	AppRoot       string   `yaml:"approot"`
	UsedHostPorts []string `yaml:"used_host_ports,omitempty,flow"`
}

// GlobalConfig is the struct defining ddev's global config
type GlobalConfig struct {
	DeveloperMode                    bool                        `yaml:"developer_mode,omitempty"`
	DockerBuildxVersion              string                      `yaml:"docker_buildx_version,omitempty"`
	FailOnHookFailGlobal             bool                        `yaml:"fail_on_hook_fail"`
	Hooks                            map[string][]map[string]any `yaml:"hooks,omitempty"`
	InstrumentationOptIn             bool                        `yaml:"instrumentation_opt_in"`
	InstrumentationQueueSize         int                         `yaml:"instrumentation_queue_size,omitempty"`
	InstrumentationReportingInterval time.Duration               `yaml:"instrumentation_reporting_interval,omitempty"`
	InstrumentationUser              string                      `yaml:"instrumentation_user,omitempty"`
	InternetDetectionTimeout         int64                       `yaml:"internet_detection_timeout_ms"`
	LastStartedVersion               string                      `yaml:"last_started_version"`
	LetsEncryptEmail                 string                      `yaml:"letsencrypt_email"`
	Messages                         MessagesConfig              `yaml:"messages,omitempty"`
	MkcertCARoot                     string                      `yaml:"mkcert_caroot"`
	NoBindMounts                     bool                        `yaml:"no_bind_mounts"`
	NoTUI                            bool                        `yaml:"no_tui,omitempty"`
	OmitContainersGlobal             []string                    `yaml:"omit_containers,flow"`
	OmitProjectNameByDefault         bool                        `yaml:"omit_project_name_by_default,omitempty"`
	OmitSnapshotOnDelete             bool                        `yaml:"omit_snapshot_on_delete,omitempty"`
	PerformanceMode                  configTypes.PerformanceMode `yaml:"performance_mode"`
	ProjectTldGlobal                 string                      `yaml:"project_tld"`
	RemoteConfig                     RemoteConfig                `yaml:"remote_config,omitempty"`
	Router                           string                      `yaml:"router,omitempty"`
	RouterBindAllInterfaces          bool                        `yaml:"router_bind_all_interfaces"`
	RouterHTTPPort                   string                      `yaml:"router_http_port,omitempty"`
	RouterHTTPSPort                  string                      `yaml:"router_https_port,omitempty"`
	RouterMailpitHTTPPort            string                      `yaml:"mailpit_http_port,omitempty"`
	RouterMailpitHTTPSPort           string                      `yaml:"mailpit_https_port,omitempty"`
	RouterXHGuiHTTPPort              string                      `yaml:"xhgui_http_port,omitempty"`
	RouterXHGuiHTTPSPort             string                      `yaml:"xhgui_https_port,omitempty"`
	ShareDefaultProvider             string                      `yaml:"share_default_provider,omitempty"`
	SimpleFormatting                 bool                        `yaml:"simple_formatting"`
	SSHAgentUpstream                 string                      `yaml:"ssh_agent_upstream,omitempty"`
	TableStyle                       string                      `yaml:"table_style"`
	TraefikMonitorPort               string                      `yaml:"traefik_monitor_port,omitempty"`
	UseHardenedImages                bool                        `yaml:"use_hardened_images"`
	UseLetsEncrypt                   bool                        `yaml:"use_letsencrypt"`
	WSL2NoWindowsHostsMgt            bool                        `yaml:"wsl2_no_windows_hosts_mgt"`
	WebEnvironment                   []string                    `yaml:"web_environment"`
	XdebugIDELocation                string                      `yaml:"xdebug_ide_location"`
	XHProfMode                       configTypes.XHProfMode      `yaml:"xhprof_mode,omitempty"`
	ProjectList                      map[string]*ProjectInfo     `yaml:"project_info,omitempty"`
}

// New returns a default GlobalConfig
func New() GlobalConfig {
	cfg := GlobalConfig{
		InternetDetectionTimeout: nodeps.InternetDetectionTimeoutDefault,
		TableStyle:               "default",
		RouterHTTPPort:           nodeps.GetDefaultRouterHTTPPort(),
		RouterHTTPSPort:          nodeps.GetDefaultRouterHTTPSPort(),
		RouterMailpitHTTPPort:    nodeps.DdevDefaultMailpitHTTPPort,
		RouterMailpitHTTPSPort:   nodeps.DdevDefaultMailpitHTTPSPort,
		RouterXHGuiHTTPPort:      nodeps.DdevDefaultXHGuiHTTPPort,
		RouterXHGuiHTTPSPort:     nodeps.DdevDefaultXHGuiHTTPSPort,
		LastStartedVersion:       "v0.0",
		NoBindMounts:             nodeps.NoBindMountsDefault,
		Router:                   types.RouterTypeTraefik,
		MkcertCARoot:             readCAROOT(),
		TraefikMonitorPort:       nodeps.TraefikMonitorPortDefault,
		ProjectTldGlobal:         nodeps.DdevDefaultTLD,
		// RemoteConfig left empty by default, will use defaults when needed but won't show in config file
	}

	return cfg
}

// EnsureGlobalConfig Make sure the global configuration has been initialized
func EnsureGlobalConfig() {
	DdevGlobalConfig = New()
	DdevProjectList = make(map[string]*ProjectInfo)
	err := ReadGlobalConfig()
	if err != nil {
		output.UserErr.Fatalf("unable to read global config: %v", err)
	}
	err = ReadProjectList()
	if err != nil {
		output.UserErr.Fatalf("unable to read global projects list: %v", err)
	}
	// Using simple formatting means we don't use colors
	if DdevGlobalConfig.SimpleFormatting {
		_ = os.Setenv("NO_COLOR", "1")
		output.DdevOutputFormatter.DisableColors = !output.ColorsEnabled()
	}
}

// GetGlobalConfigPath gets the path to global config file
func GetGlobalConfigPath() string {
	return filepath.Join(GetGlobalDdevDir(), DdevGlobalConfigName)
}

// GetProjectListPath gets the path to global projects file
func GetProjectListPath() string {
	return filepath.Join(GetGlobalDdevDir(), DdevProjectListFileName)
}

// GetDDEVBinDir returns the directory of the Mutagen config and binary
func GetDDEVBinDir() string {
	return filepath.Join(GetGlobalDdevDir(), "bin")
}

// GetMutagenPath gets the full path to the Mutagen binary
func GetMutagenPath() string {
	// Check socket path length on first call to Mutagen
	checkMutagenSocketPathLength()
	// A Mutagen command can start the daemon, which would keep inherited files open.
	closeInheritedFilesOnExecOnce.Do(closeInheritedFilesOnExec)
	return filepath.Join(GetDDEVBinDir(), mutagenBinaryName())
}

var closeInheritedFilesOnExecOnce sync.Once

// GetStandardMutagenPath returns the Mutagen binary of the global DDEV directory
// used without DDEV_XDG_CONFIG_HOME. That binary owns the Mutagen daemon
// in GetHomeMutagenDataDirectory().
func GetStandardMutagenPath() string {
	return filepath.Join(GetStandardGlobalDdevDirLocation(), "bin", mutagenBinaryName())
}

func mutagenBinaryName() string {
	if nodeps.IsWindows() {
		return "mutagen.exe"
	}
	return "mutagen"
}

var checkedMutagenSocketPathLength = false

// checkMutagenSocketPathLength tells people if the Mutagen socket path is too long.
// Mutagen may fail with this error: "unable to connect to daemon: connection timed out (is the daemon running?)"
// See https://github.com/garden-io/garden/issues/4527#issuecomment-1584286590
func checkMutagenSocketPathLength() {
	if checkedMutagenSocketPathLength {
		return
	}
	// Skip if not Linux or macOS.
	if !nodeps.IsLinux() && !nodeps.IsMacOS() {
		checkedMutagenSocketPathLength = true
		return
	}
	socketPathLength := len(mutagenSocketPath(GetMutagenDataDirectory()))
	limit := mutagenSocketPathLimit()
	if socketPathLength >= limit {
		output.UserErr.Warning(fmt.Sprintf("Path to DDEV Mutagen socket is %d characters long.\nMutagen may fail, socket path must contain less than %d characters.", limit, socketPathLength))
	}
	checkedMutagenSocketPathLength = true
}

func mutagenSocketPath(mutagenDataDirectory string) string {
	return filepath.Join(mutagenDataDirectory, "daemon", "daemon.sock")
}

// mutagenSocketPathLimit returns the length a Unix socket path must stay under.
// Limit from https://unix.stackexchange.com/a/367012
func mutagenSocketPathLimit() int {
	if nodeps.IsLinux() {
		return 108
	}
	return 104
}

// GetHomeMutagenDataDirectory returns ~/.ddev_mutagen_data_directory,
// the Mutagen data directory of the standard global DDEV directories.
func GetHomeMutagenDataDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		output.UserErr.Fatalf("Could not get home directory for current user. Is it set? err=%v", err)
	}
	return filepath.Join(home, ".ddev_mutagen_data_directory")
}

// GetMutagenDataDirectory gets the full path to the MUTAGEN_DATA_DIRECTORY
// of the global DDEV directory in use, see MutagenDataDirectoryFor().
// As a side-effect, it sets MUTAGEN_DATA_DIRECTORY, replacing any value it had.
func GetMutagenDataDirectory() string {
	mutagenDataDirectory := MutagenDataDirectoryFor(GetGlobalDdevDirLocation())
	_ = os.Setenv("MUTAGEN_DATA_DIRECTORY", mutagenDataDirectory)
	return mutagenDataDirectory
}

// MutagenDataDirectoryFor returns the Mutagen data directory of a global DDEV directory.
// ~/.ddev and ~/.config/ddev share ~/.ddev_mutagen_data_directory, so their
// sessions never move. Any other global directory, set with DDEV_XDG_CONFIG_HOME,
// gets <global dir>/mutagen_data and its own daemon, started from its own binary.
// When the daemon socket path would be too long there, a directory in the user
// cache directory, named by a hash of the global directory, is used instead.
func MutagenDataDirectoryFor(globalDdevDir string) string {
	if IsStandardGlobalDdevDir(globalDdevDir) {
		return GetHomeMutagenDataDirectory()
	}
	dataDir := filepath.Join(globalDdevDir, "mutagen_data")
	if nodeps.IsWindows() || len(mutagenSocketPath(dataDir)) < mutagenSocketPathLimit() {
		return dataDir
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	sum := sha256.Sum256([]byte(filepath.Clean(globalDdevDir)))
	shortDir := filepath.Join(base, "ddev-mutagen", hex.EncodeToString(sum[:])[:12])
	if len(mutagenSocketPath(shortDir)) < mutagenSocketPathLimit() {
		return shortDir
	}
	return dataDir
}

// IsStandardGlobalDdevDir reports whether dir is ~/.ddev or ~/.config/ddev,
// whether or not DDEV_XDG_CONFIG_HOME points to it.
func IsStandardGlobalDdevDir(dir string) bool {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return true
	}
	dir = filepath.Clean(dir)
	for _, standard := range []string{filepath.Join(userHome, ".ddev"), filepath.Join(userHome, ".config", "ddev")} {
		if dir == standard {
			return true
		}
		dirInfo, dirErr := os.Stat(dir)
		standardInfo, standardErr := os.Stat(standard)
		if dirErr == nil && standardErr == nil && os.SameFile(dirInfo, standardInfo) {
			return true
		}
	}
	return false
}

// GetDockerBuildxDestination gets the full path to the docker-buildx binary
// which is going to be downloaded in ~/.ddev/bin
func GetDockerBuildxDestination() (string, error) {
	buildxBinary := "docker-buildx"
	if nodeps.IsWindows() {
		buildxBinary = buildxBinary + ".exe"
	}
	return filepath.Join(GetDDEVBinDir(), buildxBinary), nil
}

// GetTableStyle returns the configured (string) table style
func GetTableStyle() string {
	return DdevGlobalConfig.TableStyle
}

// ValidateGlobalConfig validates global config
func ValidateGlobalConfig() error {
	if !IsValidOmitContainers(DdevGlobalConfig.OmitContainersGlobal) {
		return fmt.Errorf("invalid omit_containers: %s, must contain only %s", strings.Join(DdevGlobalConfig.OmitContainersGlobal, ","), strings.Join(GetValidOmitContainers(), ",")).(InvalidOmitContainers)
	}

	if !types.IsValidRouterType(DdevGlobalConfig.Router) {
		output.UserOut.Warnf("\nThe only valid router type is %s, but you have router: %s in your global configuration, using %s instead.\n", types.RouterTypeTraefik, DdevGlobalConfig.Router, types.RouterTypeTraefik)
		DdevGlobalConfig.Router = types.RouterTypeTraefik
	}

	if err := ValidateHooks(DdevGlobalConfig.Hooks); err != nil {
		return fmt.Errorf("invalid hooks in %s: %v", GetGlobalConfigPath(), err)
	}

	if !IsValidTableStyle(DdevGlobalConfig.TableStyle) {
		DdevGlobalConfig.TableStyle = "default"
	}

	if !IsValidXdebugIDELocation(DdevGlobalConfig.XdebugIDELocation) {
		return fmt.Errorf(`xdebug_ide_location must be IP address or one of %v`, ValidXdebugIDELocations)
	}

	return nil
}

// ReadGlobalConfig reads the global config file into DdevGlobalConfig
// Or creates the file
func ReadGlobalConfig() error {
	globalConfigFile := GetGlobalConfigPath()
	var err error

	// Can't use fileutil.FileExists() here because of import cycle.
	if _, err = os.Stat(globalConfigFile); err != nil {
		// ~/.ddev doesn't exist and running as root (only ddev hostname could do this)
		// Then create global config.
		if os.Geteuid() == 0 {
			output.UserErr.Warning("Not reading global config file because running with root privileges")
			return nil
		}
		if os.IsNotExist(err) {
			DdevGlobalConfig = New()
			err = WriteGlobalConfig(DdevGlobalConfig)
			if err != nil {
				return err
			}
		} else {
			return err
		}
	}

	err = loadGlobalConfigFiles(globalConfigFile)
	if err != nil {
		return err
	}

	caRootEnv := os.Getenv("CAROOT")
	if GetCAROOT() == "" || !fileExists(filepath.Join(DdevGlobalConfig.MkcertCARoot, "rootCA.pem")) || (caRootEnv != "" && caRootEnv != DdevGlobalConfig.MkcertCARoot) {
		DdevGlobalConfig.MkcertCARoot = readCAROOT()
	}

	if DdevGlobalConfig.DockerBuildxVersion == "" {
		DdevGlobalConfig.DockerBuildxVersion = "system"
	}

	// If they set the internetdetectiontimeout below default, reset to default
	// and ignore the setting.
	if DdevGlobalConfig.InternetDetectionTimeout < nodeps.InternetDetectionTimeoutDefault {
		DdevGlobalConfig.InternetDetectionTimeout = nodeps.InternetDetectionTimeoutDefault
	}

	// Older releases saved 80 and 443 even when users never configured router ports.
	if DdevGlobalConfig.RouterHTTPPort == "" || (nodeps.IsDevcontainer() && DdevGlobalConfig.RouterHTTPPort == nodeps.DdevDefaultRouterHTTPPort) {
		DdevGlobalConfig.RouterHTTPPort = nodeps.GetDefaultRouterHTTPPort()
	}
	if DdevGlobalConfig.RouterHTTPSPort == "" || (nodeps.IsDevcontainer() && DdevGlobalConfig.RouterHTTPSPort == nodeps.DdevDefaultRouterHTTPSPort) {
		DdevGlobalConfig.RouterHTTPSPort = nodeps.GetDefaultRouterHTTPSPort()
	}
	if DdevGlobalConfig.RouterMailpitHTTPPort == "" {
		DdevGlobalConfig.RouterMailpitHTTPPort = nodeps.DdevDefaultMailpitHTTPPort
	}
	if DdevGlobalConfig.RouterMailpitHTTPSPort == "" {
		DdevGlobalConfig.RouterMailpitHTTPSPort = nodeps.DdevDefaultMailpitHTTPSPort
	}

	if DdevGlobalConfig.TraefikMonitorPort == "" {
		DdevGlobalConfig.TraefikMonitorPort = nodeps.TraefikMonitorPortDefault
	}

	// Remove dba
	if nodeps.ArrayContainsString(DdevGlobalConfig.OmitContainersGlobal, "dba") {
		DdevGlobalConfig.OmitContainersGlobal = nodeps.RemoveItemFromSlice(DdevGlobalConfig.OmitContainersGlobal, "dba")
	}

	if DdevGlobalConfig.ProjectTldGlobal == "" {
		DdevGlobalConfig.ProjectTldGlobal = nodeps.DdevDefaultTLD
	}

	// Set default remote config URLs if empty
	if DdevGlobalConfig.RemoteConfig.RemoteConfigURL == "" {
		DdevGlobalConfig.RemoteConfig.RemoteConfigURL = DefaultRemoteConfigURL
	}
	if DdevGlobalConfig.RemoteConfig.SponsorshipDataURL == "" {
		DdevGlobalConfig.RemoteConfig.SponsorshipDataURL = DefaultSponsorshipDataURL
	}
	if DdevGlobalConfig.RemoteConfig.AddonDataURL == "" {
		DdevGlobalConfig.RemoteConfig.AddonDataURL = DefaultAddonDataURL
	}

	err = ValidateGlobalConfig()
	if err != nil {
		return err
	}

	loadedGlobalConfig = DdevGlobalConfig
	globalConfigLoaded.Store(true)

	return nil
}

// IsGlobalConfigLoaded returns true once ReadGlobalConfig has succeeded, so
// code that reads DdevGlobalConfig early can tell defaults from user settings.
func IsGlobalConfigLoaded() bool {
	return globalConfigLoaded.Load()
}

// These hold the keys global_config.*.yaml files set, global_config.yaml alone,
// and the merged result, so WriteGlobalConfig can keep override values out of global_config.yaml.
var (
	overriddenKeys     map[string]bool
	mainOnlyConfig     GlobalConfig
	loadedGlobalConfig GlobalConfig
	globalConfigLoaded atomic.Bool
)

// loadGlobalConfigFiles loads global_config.yaml into DdevGlobalConfig, then merges
// global_config.*.yaml files in lexical order.
func loadGlobalConfigFiles(globalConfigFile string) error {
	overriddenKeys = nil
	overrideFiles, err := filepath.Glob(filepath.Join(filepath.Dir(globalConfigFile), "global_config.*.y*ml"))
	if err != nil {
		return err
	}
	if len(overrideFiles) == 0 {
		err = settings.LoadGlobalConfig(globalConfigFile, &DdevGlobalConfig)
		if err != nil {
			return fmt.Errorf("unable to load DDEV global config file %s: %v", globalConfigFile, err)
		}
		return nil
	}

	mainContent, err := os.ReadFile(globalConfigFile)
	if err != nil {
		return fmt.Errorf("unable to read DDEV global config file %s: %v", globalConfigFile, err)
	}
	mainOnlyConfig = New()
	if err = settings.LoadGlobalConfigWithOverrides(mainContent, nil, &mainOnlyConfig); err != nil {
		return fmt.Errorf("unable to load DDEV global config file %s: %v", globalConfigFile, err)
	}

	overriddenKeys = map[string]bool{}
	var overrides []settings.OverrideConfig
	for _, f := range overrideFiles {
		content, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("unable to read DDEV global config file %s: %v", f, err)
		}
		var keys map[string]any
		if err = yaml.Unmarshal(content, &keys); err != nil {
			return fmt.Errorf("unable to load DDEV global config file %s: %v", f, err)
		}
		for k := range keys {
			overriddenKeys[strings.ToLower(k)] = true
		}
		overrides = append(overrides, settings.OverrideConfig{Path: f, Content: content})
	}
	if err = settings.LoadGlobalConfigWithOverrides(mainContent, overrides, &DdevGlobalConfig); err != nil {
		return fmt.Errorf("unable to load DDEV global config with overrides %v: %v", overrideFiles, err)
	}
	return nil
}

// restoreOverriddenFields puts the global_config.yaml value back into every field
// that a global_config.*.yaml file set and that has not changed since loading.
// A changed list keeps only the items added or removed since loading.
func restoreOverriddenFields(config GlobalConfig) GlobalConfig {
	if len(overriddenKeys) == 0 {
		return config
	}
	cfg := reflect.ValueOf(&config).Elem()
	loaded := reflect.ValueOf(loadedGlobalConfig)
	mainOnly := reflect.ValueOf(mainOnlyConfig)
	for i := 0; i < cfg.NumField(); i++ {
		name, _, _ := strings.Cut(cfg.Type().Field(i).Tag.Get("yaml"), ",")
		if !overriddenKeys[strings.ToLower(name)] {
			continue
		}
		if reflect.DeepEqual(cfg.Field(i).Interface(), loaded.Field(i).Interface()) {
			cfg.Field(i).Set(mainOnly.Field(i))
			continue
		}
		if now, ok := reflect.TypeAssert[[]string](cfg.Field(i)); ok {
			cfg.Field(i).Set(reflect.ValueOf(applyListChanges(mainOnly.Field(i).Interface().([]string), loaded.Field(i).Interface().([]string), now)))
		}
	}
	return config
}

// applyListChanges applies to base the items added to and removed from loaded to get now.
func applyListChanges(base, loaded, now []string) []string {
	result := []string{}
	for _, item := range base {
		if slices.Contains(loaded, item) && !slices.Contains(now, item) {
			continue
		}
		result = append(result, item)
	}
	for _, item := range now {
		if !slices.Contains(loaded, item) && !slices.Contains(result, item) {
			result = append(result, item)
		}
	}
	return result
}

// WriteGlobalConfig writes the global config into ~/.ddev.
func WriteGlobalConfig(config GlobalConfig) error {
	err := ValidateGlobalConfig()
	if err != nil {
		return err
	}

	cfgCopy := restoreOverriddenFields(config)

	// Remove some items that are defaults
	if cfgCopy.DockerBuildxVersion == "system" {
		cfgCopy.DockerBuildxVersion = ""
	}
	if cfgCopy.RouterHTTPPort == nodeps.GetDefaultRouterHTTPPort() {
		cfgCopy.RouterHTTPPort = ""
	}
	if cfgCopy.RouterHTTPSPort == nodeps.GetDefaultRouterHTTPSPort() {
		cfgCopy.RouterHTTPSPort = ""
	}

	// Overwrite PerformanceMode with effective value if empty.
	if cfgCopy.PerformanceMode == configTypes.PerformanceModeEmpty {
		cfgCopy.PerformanceMode = cfgCopy.GetPerformanceMode()
	}

	// Overwrite XHProfMode with effective value if empty.
	if cfgCopy.XHProfMode == configTypes.XHProfModeEmpty {
		cfgCopy.XHProfMode = cfgCopy.GetXHProfMode()
	}

	// Clear remote config URLs if they match defaults so they don't appear in config file
	if cfgCopy.RemoteConfig.RemoteConfigURL == DefaultRemoteConfigURL {
		cfgCopy.RemoteConfig.RemoteConfigURL = ""
	}
	if cfgCopy.RemoteConfig.SponsorshipDataURL == DefaultSponsorshipDataURL {
		cfgCopy.RemoteConfig.SponsorshipDataURL = ""
	}
	if cfgCopy.RemoteConfig.AddonDataURL == DefaultAddonDataURL {
		cfgCopy.RemoteConfig.AddonDataURL = ""
	}

	// We only have one router, so this field is old, and when writing we can omitempty
	cfgCopy.Router = ""

	cfgbytes, err := yaml.Marshal(cfgCopy)
	if err != nil {
		return err
	}

	// Append current image information
	instructions := `
# You can turn off usage of the
# ddev-ssh-agent and ddev-router containers with
# omit_containers: [ddev-ssh-agent, ddev-router]

# You can opt in or out of sending instrumentation to the DDEV developers with
# instrumentation_opt_in: true # or false

# Maximum number of collected events in the local queue. If reached, collected
# data is sent.
# instrumentation_queue_size: 100

# Reporting interval in hours. If the last report was longer ago, collected
# data is sent.
# instrumentation_reporting_interval: 24

# Can be used to give DDEV specific info about who you are
# instrumentation_user: <your_username> 

# last_started_version: ""
# The last DDEV version that was started (informational only)

# mkcert_caroot: ""
# Absolute path to the directory containing mkcert certificates (from 'mkcert -CAROOT')

# no_bind_mounts: false
# Whether to disable Docker bind mounts

# no_tui: false
# Whether to disable the TUI (terminal user interface) when running the 'ddev' command without arguments

# omit_project_name_by_default: false
# If true, 'ddev config' will not write a 'name' field
# in '.ddev/config.yaml' unless you use --name=NAME.

# omit_snapshot_on_delete: false
# If true, 'ddev delete' will omit the database snapshot by default.
# This can still be overridden per-command with --omit-snapshot=false.

# override_config: false
# global_config.*.yaml files in this directory, like global_config.local.yaml,
# are merged over this file in alphabetical order, and DDEV never writes
# their values here. Lists are merged, so a merge can't empty one, but with
# "override_config: true" in a global_config.*.yaml file,
# 'web_environment: []' or 'omit_containers: []' takes effect.
# 'override_config' affects only the global_config.*.yaml file it exists in.

# performance_mode: "<default for the OS>"
# DDEV offers performance optimization strategies to improve the filesystem
# performance depending on your host system. Can be overridden with the project
# config.
#
# Possible values are:
#   - "none":    disables performance optimization.
#   - "mutagen": enables Mutagen.
#
# See https://docs.ddev.com/en/stable/users/install/performance/#mutagen

# You can set the global project_tld. This way any project will use this TLD.
# If not set, the local project_tld is used, or the default of DDEV.
# project_tld: ""

# You can inject environment variables into the web container with:
# web_environment:
#   - SOMEENV=somevalue
#   - SOMEOTHERENV=someothervalue

# Adjust the default table style used in ddev list and describe
# table_style: default
# table_style: bold
# table_style: bright

# Whether to disable most 'ddev list' and 'ddev describe' table formatting and implicitly set NO_COLOR=1.
# simple_formatting: false

# ssh_agent_upstream: ""
# Make ddev-ssh-agent relay to an SSH agent you already run instead of its own.
# "host" uses the agent your Docker provider forwards ($SSH_AUTH_SOCK on Linux),
# or give an absolute socket path, such as /home/<you>/.1password/agent.sock.
# See https://docs.ddev.com/en/stable/users/usage/cli/#using-an-existing-ssh-agent

# In unusual cases the default value to wait to detect internet availability is too short.
# You can adjust this value higher to make it less likely that DDEV will declare internet
# unavailable, but DDEV may wait longer on some commands. This should not be set below the default of 3000 ms
# DDEV will ignore low values, as they're not useful
# internet_detection_timeout_ms: 3000

# You can enable 'ddev start' to be interrupted by a failing hook with
# fail_on_hook_fail: true

# router_http_port: "80"
# Router port used for HTTP (default: 8080 in devcontainers), can be overridden in project config

# router_https_port: "443"
# Router port used for HTTPS (default: 8443 in devcontainers), can be overridden in project config

# mailpit_http_port: "8025"
# Router port used for Mailpit HTTP, can be overridden in project config

# mailpit_https_port: "8026"
# Router port used for Mailpit HTTPS, can be overridden in project config

# xhprof_mode: [prepend|xhgui]
# Default is "xhgui"

# developer_mode: true # (defaults to false) is not used at this time

# router_bind_all_interfaces: false  # (defaults to false)
#    If true, ddev-router will bind HTTP/S and Mailpit ports on all
#    network interfaces instead of localhost, so others on your local network can
#    access those ports. Note that this exposes the Mailpit ports as well, which
#    can be a major security issue, so choose wisely.

# use_hardened_images: false
# With hardened images, a container that is exposed to the internet is
# a harder target, although not as hard as a fully-secured host.
# sudo and Mailpit are removed, and since the web container
# is run only as the owning user, only project files might be changed
# if a CMS or PHP bug allowed creating or altering files, and
# permissions should not allow escalation.

# xdebug_ide_location: ""
# It's unusual to change this option, and we don't recommend it.
# Ask for help in one of our support channels before changing it unless you understand its use completely.
# In some cases, especially WSL2, the IDE may be set up in different ways
# For example, if in WSL2 PhpStorm is running the Linux version inside WSL2
# or if using JetBrains Gateway
# then set xdebug_ide_location: "wsl2"
# If using VS Code Language Server, which listens inside the container
# then set xdebug_ide_location: "container"

# Let's Encrypt:
# This integration is entirely experimental; your mileage may vary.
# * Your host must be directly internet-connected.
# * DNS for the hostname must be set to point to the host in question
# * You must have router_bind_all_interfaces: true or else Let's Encrypt
#   will not be able to reach the router (and nobody will be able to access your site)
# * You will need to add a startup script to start your sites after a host reboot.
# * If using several sites at a single top-level domain, you'll probably want to set
#   project_tld to that top-level domain. Otherwise, you can use additional-hostnames or
#   additional_fqdns.
#
# use_letsencrypt: false
# (Experimental, only useful on an internet-based server)
# Set to true if certificates are to be obtained from https://letsencrypt.org/

# letsencrypt_email: <email>
# Email to be used for experimental letsencrypt certificates

# fail_on_hook_fail: false
# Decide whether 'ddev start' should be interrupted by a failing hook

# hooks:
#   post-start:
#     - exec: "echo hello from a global hook"
# Hooks that run for every project, in addition to the project's own hooks.
# See https://docs.ddev.com/en/stable/users/configuration/hooks/#global-hooks

# traefik_monitor_port: "10999"
# Change this only if you're having conflicts with some
# service that needs port 10999

# xhgui_http_port: "8143"
# Router port used for XHGui HTTP, can be overridden in project config

# xhgui_https_port: "8142"
# Router port used for XHGui HTTPS, can be overridden in project config

# wsl2_no_windows_hosts_mgt: false
# It's unusual to change this option, and we don't recommend it.
# On Windows, it may prevent site access when using a custom project_tld or working offline.
# On WSL2, by default the Windows-side hosts file (normally C:\Windows\system32\drivers\etc\hosts)
# is used for hosts file management, but doing that requires running sudo and ddev.exe on
# Windows side; you may not want this if you're running your browser in WSL2 or for
# various other reasons.

# docker_buildx_version: "system"
# Controls docker-buildx usage and should only be used in specific cases like troubleshooting.
# "system" (default) uses the docker-buildx already installed.
# Can be set to a specific version like "0.33.0".

# messages:
#   ticker_interval: 20 // Interval in hours to show ticker messages, -1 disables the ticker
# Controls the display of the ticker messages.

# remote_config - Intended for debugging only, should not be changed.
# Controls the download of the remote config and sponsorship data. Please do not change.
#remote_config:
#  update_interval: 24 # Interval in hours to download the remote config, sponsorship and add-on data; 0 or less uses the defaults
#  remote_config_url: "https://raw.githubusercontent.com/ddev/remote-config/main/remote-config.jsonc"
#  sponsorship_data_url: "https://ddev.com/s/sponsorship-data.json"
#  addon_data_url: "https://addons.ddev.com/addons.json"
`
	cfgbytes = append(cfgbytes, instructions...)

	err = os.WriteFile(GetGlobalConfigPath(), cfgbytes, 0644)
	if err != nil {
		return err
	}

	return nil
}

// UpdateGlobalConfig rereads global_config.yaml, applies change, and writes
// it, so a command that waited on the user doesn't revert a change another
// ddev process made in the meantime.
func UpdateGlobalConfig(change func(config *GlobalConfig)) error {
	DdevGlobalConfig = New()
	if err := ReadGlobalConfig(); err != nil {
		return err
	}
	change(&DdevGlobalConfig)
	return WriteGlobalConfig(DdevGlobalConfig)
}

// ReadProjectList reads the global projects file into DdevProjectList
// Or creates the file
func ReadProjectList() error {
	globalProjectsFile := GetProjectListPath()
	var err error

	// Can't use fileutil.FileExists() here because of import cycle.
	if _, err = os.Stat(globalProjectsFile); err != nil {
		// ~/.ddev doesn't exist and running as root (only ddev hostname could do this)
		// Then create global projects list.
		if os.Geteuid() == 0 {
			output.UserErr.Warning("Not reading global projects file because running with root privileges")
			return nil
		}
		if os.IsNotExist(err) {
			// If someone upgrades from an earlier version, the global config may hold the project list.
			if len(DdevGlobalConfig.ProjectList) > 0 {
				DdevProjectList = DdevGlobalConfig.ProjectList
				err = WriteProjectList(DdevProjectList)
				if err != nil {
					return err
				}
				// Clean up deprecated project list
				DdevGlobalConfig.ProjectList = nil
				err = WriteGlobalConfig(DdevGlobalConfig)
				// Whether there's an error or nil here we want to return
				return err
			}

			// Write an empty file - we have no known projects
			err = os.WriteFile(GetProjectListPath(), make([]byte, 0), 0644)
		}

		// Whether there's an error or nil here we want to return
		return err
	}

	unlock := lockProjectList()
	projects, err := loadProjectListFile()
	unlock()
	if err != nil {
		return err
	}
	dropIncompleteProjects(projects, true)
	DdevProjectList = projects

	// Clean up the deprecated DdevGlobalConfig.ProjectList if it not nil,
	// but only if the new one DdevProjectList is not nil (for safe migration).
	if DdevGlobalConfig.ProjectList != nil && DdevProjectList != nil {
		DdevGlobalConfig.ProjectList = nil
		err := WriteGlobalConfig(DdevGlobalConfig)
		// Whether there's an error or nil here we want to return
		return err
	}

	return nil
}

const projectListLockTimeout = 30 * time.Second

// projectListLockGaveUp is set once this process times out on the lock, so
// that one ddev command pays the timeout once, not on every list access.
var projectListLockGaveUp atomic.Bool

// lockProjectList serializes reads and read-modify-write cycles of the
// project list across ddev processes. It is held only for file I/O, never
// across hooks or prompts, so a long wait means a stopped holder; after
// projectListLockTimeout it warns and continues unlocked.
func lockProjectList() (unlock func()) {
	noop := func() {}
	// A lock file created by root would lock out the user's own ddev.
	if os.Geteuid() == 0 || projectListLockGaveUp.Load() {
		return noop
	}
	fl := flock.New(GetProjectListPath() + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), projectListLockTimeout)
	defer cancel()
	locked, err := fl.TryLockContext(ctx, 20*time.Millisecond)
	if err != nil || !locked {
		_ = fl.Close()
		projectListLockGaveUp.Store(true)
		output.UserErr.Warningf("Unable to lock %s, continuing without it: %v", fl.Path(), err)
		return noop
	}
	return func() {
		_ = fl.Unlock()
		_ = fl.Close()
	}
}

// loadProjectListFile reads the project list from disk with the lock held.
// An unparseable list is set aside rather than blocking every command,
// since projects re-register on `ddev start`.
func loadProjectListFile() (map[string]*ProjectInfo, error) {
	globalProjectsFile := GetProjectListPath()
	source, err := os.ReadFile(globalProjectsFile)
	if os.IsNotExist(err) {
		return map[string]*ProjectInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read global projects file %s: %v", globalProjectsFile, err)
	}

	projects := map[string]*ProjectInfo{}
	err = yaml.Unmarshal(source, &projects)
	if err != nil {
		badFile := globalProjectsFile + ".bad"
		projects = map[string]*ProjectInfo{}
		if renameErr := os.Rename(globalProjectsFile, badFile); renameErr != nil {
			// Another ddev process may have set it aside while we ran unlocked.
			if os.IsNotExist(renameErr) {
				return projects, nil
			}
			return nil, fmt.Errorf("unable to move unparseable global projects file %s to %s: %v", globalProjectsFile, badFile, renameErr)
		}
		output.UserErr.Warningf("Unable to parse global projects file %s, moved it to %s and started with an empty project list: %v", globalProjectsFile, badFile, err)
		return projects, WriteProjectList(projects)
	}
	if projects == nil {
		projects = map[string]*ProjectInfo{}
	}
	return projects, nil
}

// updateProjectList applies change to the list as it is on disk now, not to
// the copy this process loaded at startup, so that concurrent ddev commands
// don't drop each other's projects. DdevProjectList is refreshed either way.
func updateProjectList(change func(projects map[string]*ProjectInfo) error) error {
	unlock := lockProjectList()
	defer unlock()
	projects, err := loadProjectListFile()
	if err != nil {
		return err
	}
	// ReadProjectList already warned about these at startup.
	dropIncompleteProjects(projects, false)
	DdevProjectList = projects
	if err = change(projects); err != nil {
		return err
	}
	return WriteProjectList(projects)
}

// dropIncompleteProjects removes entries without a name or approot, which
// no ddev command can use.
func dropIncompleteProjects(projects map[string]*ProjectInfo, warn bool) {
	for name, project := range projects {
		if name == "" || project == nil || project.AppRoot == "" {
			if warn {
				output.UserErr.Warningf("Project '%s' in global project list has incomplete configuration and has been ignored.", name)
			}
			delete(projects, name)
		}
	}
}

// WriteProjectList writes the global projects list into ~/.ddev.
func WriteProjectList(projects map[string]*ProjectInfo) error {
	// Prepare projects file content
	projectsBytes, err := yaml.Marshal(projects)
	if err != nil {
		return err
	}

	// Other ddev processes, such as the TUI, may read the list mid-write, and
	// ReadProjectList sets aside a list it cannot parse.
	return nodeps.WriteFileAtomic(GetProjectListPath(), projectsBytes, 0644)
}

// GetGlobalDdevDir returns the DDEV global config directory, and creates it as needed.
func GetGlobalDdevDir() string {
	ddevDir := GetGlobalDdevDirLocation()
	// Create the directory if it is not already present.
	if _, err := os.Stat(ddevDir); os.IsNotExist(err) {
		// If they happen to be running as root/sudo, we won't create the directory
		// but act like we did. This should only happen for ddev hostname, which
		// doesn't need config or access to this dir anyway.
		if os.Geteuid() == 0 {
			return ddevDir
		}
		err = os.MkdirAll(ddevDir, 0755)
		if err != nil {
			output.UserErr.Fatalf("Failed to create required directory %s, err: %v", ddevDir, err)
		}
	}
	// config.yaml is not allowed in ~/.ddev, can only result in disaster
	// so remove it if it happens to be discovered globally
	badFile := filepath.Join(ddevDir, "config.yaml")
	if _, err := os.Stat(badFile); err == nil {
		_ = os.Remove(filepath.Join(badFile))
	}
	return ddevDir
}

// GetGlobalDdevDirLocation returns the global config directory location to be used by DDEV:
// $DDEV_XDG_CONFIG_HOME/ddev if $DDEV_XDG_CONFIG_HOME is set (all platforms),
// ~/.config/ddev if this directory exists on Linux/WSL2 only,
// ~/.ddev otherwise.
func GetGlobalDdevDirLocation() string {
	userHome, err := os.UserHomeDir()
	if err != nil {
		output.UserErr.Fatalf("Could not get home directory for current user. Is it set? err=%v", err)
	}

	// If $DDEV_XDG_CONFIG_HOME is set, use $DDEV_XDG_CONFIG_HOME/ddev (all platforms).
	// Handle ~/xxx without failure.
	ddevXdgConfigHome := os.Getenv("DDEV_XDG_CONFIG_HOME")
	if strings.HasPrefix(ddevXdgConfigHome, `~`) {
		ddevXdgConfigHome = userHome + ddevXdgConfigHome[1:]
	}
	if ddevXdgConfigHome != "" {
		return filepath.Join(ddevXdgConfigHome, "ddev")
	}
	return GetStandardGlobalDdevDirLocation()
}

// GetStandardGlobalDdevDirLocation returns the global config directory location
// used when $DDEV_XDG_CONFIG_HOME is not set:
// ~/.config/ddev if this directory exists on Linux/WSL2 only,
// ~/.ddev otherwise.
func GetStandardGlobalDdevDirLocation() string {
	userHome, err := os.UserHomeDir()
	if err != nil {
		output.UserErr.Fatalf("Could not get home directory for current user. Is it set? err=%v", err)
	}
	userHomeDotDdev := filepath.Join(userHome, ".ddev")

	// If Linux and ~/.ddev doesn't exist and
	// ~/.config/ddev exists, use it,
	// we don't create this directory.
	stat, userHomeDotDdevErr := os.Stat(userHomeDotDdev)
	userHomeDotDdevIsDir := userHomeDotDdevErr == nil && stat.IsDir()
	if nodeps.IsLinux() && !userHomeDotDdevIsDir {
		// Use the standard ~/.config/ddev location on Linux/WSL2.
		// We intentionally use ~/.config rather than using os.UserConfigDir(),
		// which would honor $XDG_CONFIG_HOME. Use DDEV_XDG_CONFIG_HOME to relocate.
		linuxDir := filepath.Join(userHome, ".config", "ddev")
		if _, err := os.Stat(linuxDir); err == nil {
			return linuxDir
		}
	}
	// Otherwise, use ~/.ddev
	// It will be created if it doesn't exist.

	return userHomeDotDdev
}

// CheckForMultipleGlobalDdevDirs returns an error if a global DDEV config exists in a
// location other than the one DDEV uses, so the user can remove or relocate it.
// Leftover config at a no-longer-honored $XDG_CONFIG_HOME/ddev is reported with
// instructions to set DDEV_XDG_CONFIG_HOME or remove it. A stale ~/.ddev or, on Linux,
// ~/.config/ddev is also reported; when both Linux standard locations exist, ~/.ddev
// wins by precedence but either is valid.
func CheckForMultipleGlobalDdevDirs() error {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	actualDdevDir := filepath.Clean(GetGlobalDdevDirLocation())
	userHomeDotDdev := filepath.Join(userHome, ".ddev")
	linuxConfigDdevDir := filepath.Clean(filepath.Join(userHome, ".config", "ddev"))

	// Show a warning about leftover config at $XDG_CONFIG_HOME/ddev if DDEV_XDG_CONFIG_HOME is not set
	if os.Getenv("DDEV_XDG_CONFIG_HOME") == "" {
		if xdgConfigHome := os.Getenv("XDG_CONFIG_HOME"); xdgConfigHome != "" {
			if strings.HasPrefix(xdgConfigHome, `~`) {
				xdgConfigHome = userHome + xdgConfigHome[1:]
			}
			xdgDdevDir := filepath.Clean(filepath.Join(xdgConfigHome, "ddev"))
			// On Linux, we don't want to warn about existing ~/.config/ddev
			recognizedOnLinux := nodeps.IsLinux() && xdgDdevDir == linuxConfigDdevDir
			if xdgDdevDir != actualDdevDir && !recognizedOnLinux {
				if _, err := os.Stat(xdgDdevDir); err == nil {
					return fmt.Errorf("found a leftover DDEV global config at %q; DDEV no longer honors XDG_CONFIG_HOME, so it is not being used. To keep using it, set DDEV_XDG_CONFIG_HOME=%q; otherwise remove %q", xdgDdevDir, xdgConfigHome, xdgDdevDir)
				}
			}
		}
	}

	// ~/.ddev and, on Linux, ~/.config/ddev are both recognized locations. If a
	// recognized location other than the active one holds config, point it out.
	cleanUserHomeDotDdev := filepath.Clean(userHomeDotDdev)
	candidates := []string{cleanUserHomeDotDdev}
	if nodeps.IsLinux() {
		candidates = append(candidates, linuxConfigDdevDir)
	}
	for _, candidate := range candidates {
		if candidate == actualDdevDir {
			continue
		}
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		// On Linux both locations are standard, so explain that either can be
		// removed rather than naming only one.
		if actualDdevDir == cleanUserHomeDotDdev && candidate == linuxConfigDdevDir {
			return fmt.Errorf("multiple global DDEV configurations found, both %q and %q exist; %q is in use because it takes precedence. To use %q instead, remove %q; otherwise remove %q to avoid confusion", actualDdevDir, candidate, actualDdevDir, candidate, actualDdevDir, candidate)
		}
		return fmt.Errorf("multiple global DDEV configurations found, %q is in use; %q is not used and can be removed to avoid confusion", actualDdevDir, candidate)
	}

	return nil
}

// IsValidOmitContainers is a helper function to determine if the OmitContainers array is valid
func IsValidOmitContainers(containerList []string) bool {
	for _, containerName := range containerList {
		if _, ok := ValidOmitContainers[containerName]; !ok {
			return false
		}
	}
	return true
}

// GetValidOmitContainers is a helper function that returns a list of valid containers for OmitContainers.
func GetValidOmitContainers() []string {
	s := make([]string, 0, len(ValidOmitContainers))

	for p := range ValidOmitContainers {
		s = append(s, p)
	}

	return s
}

// HostPostIsAllocated returns the project name that has allocated
// the port, or empty string.
func HostPostIsAllocated(port string) string {
	for project, item := range DdevProjectList {
		if nodeps.ArrayContainsString(item.UsedHostPorts, port) {
			return project
		}
	}
	return ""
}

// CheckHostPortsAvailable checks GlobalDdev UsedHostPorts to see if requested ports are available.
func CheckHostPortsAvailable(projectName string, ports []string) error {
	for _, port := range ports {
		allocatedProject := HostPostIsAllocated(port)
		if allocatedProject != projectName && allocatedProject != "" {
			return fmt.Errorf("host port %s has already been allocated to project %s", port, allocatedProject)
		}
	}
	return nil
}

// SetProjectAppRoot sets the approot in the ProjectInfo of global config
func SetProjectAppRoot(projectName string, appRoot string) error {
	return UpdateProject(projectName, appRoot, nil)
}

// UpdateProject registers a project's approot and, when ports is not nil,
// its reserved host ports, failing if another project already holds the
// approot's name with a different approot or holds one of the ports.
func UpdateProject(projectName string, appRoot string, ports []string) error {
	if projectName == "" {
		return fmt.Errorf("cannot register project root %s with an empty project name", appRoot)
	}
	// Can't use fileutil.FileExists because of import cycle.
	if _, err := os.Stat(appRoot); err != nil {
		return fmt.Errorf("project %s project root %s does not exist", projectName, appRoot)
	}
	return updateProjectList(func(projects map[string]*ProjectInfo) error {
		if p := projects[projectName]; p != nil && p.AppRoot != appRoot {
			return fmt.Errorf("project %s project root is already set to %s, refusing to change it to %s; you can `ddev stop --unlist %s` and start again if the listed project root is in error", projectName, p.AppRoot, appRoot, projectName)
		}
		if err := CheckHostPortsAvailable(projectName, ports); err != nil {
			return err
		}
		if projects[projectName] == nil {
			projects[projectName] = &ProjectInfo{}
		}
		projects[projectName].AppRoot = appRoot
		if ports != nil {
			projects[projectName].UsedHostPorts = ports
		}
		return nil
	})
}

// GetProject returns a project given name provided,
// or nil if not found.
func GetProject(projectName string) *ProjectInfo {
	project, ok := DdevProjectList[projectName]
	if !ok {
		return nil
	}
	return project
}

// RemoveProjectInfo removes the ProjectInfo line for a project
func RemoveProjectInfo(projectName string) error {
	return updateProjectList(func(projects map[string]*ProjectInfo) error {
		delete(projects, projectName)
		return nil
	})
}

// GetGlobalProjectList returns the global project list map
func GetGlobalProjectList() map[string]*ProjectInfo {
	return DdevProjectList
}

// GetCAROOT is a wrapper on global config
func GetCAROOT() string {
	_, err := exec.LookPath("mkcert")
	if err != nil {
		return ""
	}
	return DdevGlobalConfig.MkcertCARoot
}

// readCAROOT returns fresh CAROOT without checking for errors
func readCAROOT() string {
	caRoot, _ := ReadCAROOTDetails()
	return caRoot
}

// ReadCAROOTDetails verifies that the mkcert command is available and its CA keys readable.
// 1. Find out CAROOT
// 2. Look there to see if key/crt are readable
// 3. If not, see if mkcert is even available, return empty
func ReadCAROOTDetails() (string, error) {
	_, err := exec.LookPath("mkcert")
	if err != nil {
		recommendedCommand := "with your OS package manager"
		if nodeps.IsMacOS() {
			recommendedCommand = "with `brew install mkcert nss`"
		} else if nodeps.IsWindows() {
			recommendedCommand = "with `choco install -y mkcert`"
		}
		return "", fmt.Errorf("mkcert not found. Install it %s to trust HTTPS, then run `mkcert -install`", recommendedCommand)
	}
	out, err := exec.Command("mkcert", "-CAROOT").Output()
	if err != nil {
		return "", fmt.Errorf("error running `mkcert -CAROOT`: %v; use `ddev utility tls-diagnose` for troubleshooting", err)
	}
	caRoot := strings.TrimSpace(string(out))
	if !fileIsReadable(filepath.Join(caRoot, "rootCA-key.pem")) || !fileExists(filepath.Join(caRoot, "rootCA.pem")) {
		caRootFrom := `mkcert -CAROOT`
		if caRootEnv := os.Getenv("CAROOT"); caRootEnv != "" {
			caRootFrom = fmt.Sprintf("CAROOT=%q", caRootEnv)
		} else if caRoot != "" {
			caRootFrom = fmt.Sprintf("`mkcert -CAROOT` at %q", caRoot)
		}
		wsl2Hint := ""
		if nodeps.IsWSL2() {
			wsl2Hint = ", verify Windows interop is working: run `wsl --shutdown`, then restart WSL"
		}
		return "", fmt.Errorf("mkcert CA files are not readable from %s; run `mkcert -install` to trust HTTPS%s; use `ddev utility tls-diagnose` for troubleshooting", caRootFrom, wsl2Hint)
	}
	return caRoot, nil
}

// fileIsReadable checks to make sure a file exists and is readable
// Copied from fileutil because of import cycles
func fileIsReadable(name string) bool {
	file, err := os.OpenFile(name, os.O_RDONLY, 0666)
	if err != nil {
		return false
	}
	file.Close()
	return true
}

// fileExists checks a file's existence
// Copied from fileutil because of import cycles
func fileExists(name string) bool {
	if _, err := os.Stat(name); err != nil {
		if os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// IsInternetActiveAlreadyChecked flags whether it's been checked
var IsInternetActiveAlreadyChecked = false

// IsInternetActiveResult is the result of the check
var IsInternetActiveResult = false

// IsInternetActiveErr is any error from the check
var IsInternetActiveErr error

// IsInternetActiveNetResolver wraps the standard DNS resolver.
// In order to override net.DefaultResolver with a stub, we have to define an
// interface on our own since there is none from the standard library.
var IsInternetActiveNetResolver interface {
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
} = net.DefaultResolver

// IsInternetActive checks to see if we have a viable
// internet connection. It tries a quick DNS query.
// This requires that the named record be query-able.
// This check will only be made once per command run.
func IsInternetActive() bool {
	// if this was already checked, return the result
	if IsInternetActiveAlreadyChecked {
		return IsInternetActiveResult
	}

	timeout := time.Duration(DdevGlobalConfig.InternetDetectionTimeout) * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Test by using Cloudflare's one.one.one.one DNS.
	testHostname := "one.one.one.one"
	addrs, err := IsInternetActiveNetResolver.LookupIP(ctx, "ip4", testHostname)

	// Internet is active (active == true) if both err and ctx.Err() were nil
	active := err == nil && ctx.Err() == nil
	// Remember the result to not call this twice
	IsInternetActiveAlreadyChecked = true
	IsInternetActiveResult = active
	if !active {
		IsInternetActiveErr = fmt.Errorf("unable to resolve testHostname=%s, addrs=%v, internet_detection_timeout_ms=%dms: %w", testHostname, addrs, DdevGlobalConfig.InternetDetectionTimeout, err)
		if ctx.Err() != nil {
			IsInternetActiveErr = fmt.Errorf("%w; context error: %v", IsInternetActiveErr, ctx.Err())
		}
	}

	return active
}

// GetRequiredDockerBuildxVersion returns the docker-buildx version DDEV should download,
// or empty string when docker_buildx_version is "system" (the default), meaning no download.
func GetRequiredDockerBuildxVersion() string {
	v := strings.TrimPrefix(DdevGlobalConfig.DockerBuildxVersion, "v")
	if v == "system" || v == "" {
		return ""
	}
	return v
}

// GetRouterURL Return the Traefik router URL
func GetRouterURL() string {
	routerURL := ""
	routerURL = "http://127.0.0.1:" + DdevGlobalConfig.TraefikMonitorPort

	return routerURL
}

// GetGlobalConfigYAML returns the global DDEV configuration as YAML
// This provides access to global settings that affect all DDEV projects
func GetGlobalConfigYAML() ([]byte, error) {
	// Marshal the global configuration to YAML
	globalConfigYAML, err := yaml.Marshal(&DdevGlobalConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal global configuration to YAML: %v", err)
	}

	return globalConfigYAML, nil
}
