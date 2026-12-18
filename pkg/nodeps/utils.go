package nodeps

import (
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/term"
)

// ArrayContainsString returns true if slice contains element
func ArrayContainsString(slice []string, element string) bool {
	if slice == nil {
		return false
	}
	return !(PosString(slice, element) == -1)
}

// PosString returns the first index of element in slice.
// If slice does not contain element, returns -1.
func PosString(slice []string, element string) int {
	for index, elem := range slice {
		if elem == element {
			return index
		}
	}
	return -1
}

// RemoveItemFromSlice returns a slice with item removed
// If the item does not exist, the slice is unchanged
// This is quite slow in the scheme of things, so shouldn't
// be used without examination
func RemoveItemFromSlice(slice []string, item string) []string {
	pos := PosString(slice, item)
	if pos != -1 {
		// Remove the element at index i from a.
		copy(slice[pos:], slice[pos+1:]) // Shift slice[pos+1:] left one index.
		slice[len(slice)-1] = ""         // Erase last element (write zero value).
		slice = slice[:len(slice)-1]     // Truncate slice.
	}
	return slice
}

// RandomString creates a random string with a set length
// From https://www.calhoun.io/creating-random-strings-in-go/
// We don't need rand.Rand here for seed, see https://pkg.go.dev/math/rand#Seed
func RandomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyz"

	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return string(b)
}

// IsMacOS returns true if running on macOS
func IsMacOS() bool {
	return runtime.GOOS == "darwin"
}

// IsAppleSilicon returns true if running on macOS M Series
func IsAppleSilicon() bool {
	return IsMacOS() && runtime.GOARCH == "arm64"
}

// IsWindows returns true if running on Windows
func IsWindows() bool {
	return runtime.GOOS == "windows"
}

// IsLinux returns true if running on Linux or inside WSL2
func IsLinux() bool {
	return runtime.GOOS == "linux"
}

// IsCodespaces returns true if running on GitHub Codespaces
func IsCodespaces() bool {
	if IsEnvTrue("DDEV_PRETEND_CODESPACES") {
		return true
	}
	return IsLinux() && os.Getenv("CODESPACES") == "true"
}

// CodespacesEnvFile holds the Codespaces variables, which shells that are not
// login shells (such as `gh codespace ssh -- cmd`) don't have in their environment.
var CodespacesEnvFile = "/workspaces/.codespaces/shared/.env"

// GetCodespacesEnv returns a Codespaces variable such as CODESPACE_NAME from the
// environment, or from CodespacesEnvFile when the environment doesn't have it.
func GetCodespacesEnv(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	contents, err := os.ReadFile(CodespacesEnvFile)
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(contents), "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// GetDefaultRouterHTTPPort returns the default router HTTP port. In a devcontainer it
// is 8080, because port 80 can't be forwarded to an unprivileged port on the user's computer.
func GetDefaultRouterHTTPPort() string {
	if IsDevcontainer() {
		return "8080"
	}
	return DdevDefaultRouterHTTPPort
}

// GetDefaultRouterHTTPSPort returns the default router HTTPS port, 8443 in a devcontainer.
func GetDefaultRouterHTTPSPort() string {
	if IsDevcontainer() {
		return "8443"
	}
	return DdevDefaultRouterHTTPSPort
}

// IsDevcontainer returns true if running in any Devcontainer (including Codespaces)
func IsDevcontainer() bool {
	if IsEnvTrue("DDEV_PRETEND_DEVCONTAINER") {
		return true
	}
	return IsLinux() && (os.Getenv("CODESPACES") == "true" || os.Getenv("IN_DEVCONTAINER") == "true")
}

// GetWSLDistro returns the WSL2 distro name if on Linux
func GetWSLDistro() string {
	wslDistro := ""
	if IsLinux() {
		wslDistro = os.Getenv("WSL_DISTRO_NAME")
	}
	return wslDistro
}

// IsLetter returns true if all chars in string are alpha
func IsLetter(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// IsInteger returns true if the string is integer
func IsInteger(s string) bool {
	_, err := strconv.ParseInt(s, 0, 64)
	return err == nil
}

// GetTerminalWidthHeight returns the width and height of the terminal f writes
// to, or 80x24 when f isn't a terminal or reports a zero size, as a pty with
// no size set does.
func GetTerminalWidthHeight(f *os.File) (int, int) {
	if term.IsTerminal(int(f.Fd())) {
		width, height, err := term.GetSize(int(f.Fd()))
		if err == nil && width > 0 && height > 0 {
			return width, height
		}
	}
	return 80, 24
}

// IsIPAddress returns true if ip is ipv4 or ipv6 address
func IsIPAddress(ip string) bool {
	if net.ParseIP(ip) != nil {
		return true
	}
	return false
}

// GrepStringInBuffer finds strings that match needle
func GrepStringInBuffer(buffer string, needle string) []string {
	re := regexp.MustCompilePOSIX(needle)
	// Fixed: OLD code used FindStringSubmatch() which only returned first match
	// Example: ddev-redis-php has multiple "require" statements but only first was found
	// NEW code uses FindAllString() to return all matches for proper validation
	matches := re.FindAllString(buffer, -1)
	return matches
}

// PathWithSlashesToArray returns an array of all possible paths separated by slashes out
// of a single one.
// i.e. path/to/file will return {"path", "path/to", "path/to/file"}
func PathWithSlashesToArray(path string) []string {
	var paths []string
	var partial string
	for p := range strings.SplitSeq(path, "/") {
		partial += p
		if len(partial) > 0 {
			paths = append(paths, partial)
		}
		partial += "/"
	}
	return paths
}

// ParseURL parses a URL and returns the scheme, URL without port, and port
// If the URL doesn't have an explicit port, returns the default port for the scheme
func ParseURL(rawURL string) (scheme string, urlWithoutPort string, port string) {
	if rawURL == "" {
		return "", "", ""
	}

	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "", "", ""
	}

	// Check if the URL has a valid scheme
	scheme = parsedURL.Scheme
	if scheme != "http" && scheme != "https" {
		return "", "", ""
	}

	// Get URL without port
	urlWithoutPort = fmt.Sprintf("%s://%s", parsedURL.Scheme, parsedURL.Hostname())

	// Get port
	if parsedURL.Port() != "" {
		port = parsedURL.Port()
	} else if parsedURL.Scheme == "https" {
		port = "443"
	} else {
		port = "80"
	}

	return scheme, urlWithoutPort, port
}

// IsEnvTrue returns true if the given environment variable
// has a value accepted by strconv.ParseBool.
func IsEnvTrue(envVar string) bool {
	val, _ := strconv.ParseBool(os.Getenv(envVar))
	return val
}

// IsEnvFalse returns the opposite of IsEnvTrue
func IsEnvFalse(envVar string) bool {
	return !IsEnvTrue(envVar)
}

// WriteFileAtomicKeepMode is WriteFileAtomic for files a user may chmod:
// an existing file keeps its mode, and defaultPerm applies only to a new file.
func WriteFileAtomicKeepMode(path string, data []byte, defaultPerm os.FileMode) error {
	perm := defaultPerm
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	return WriteFileAtomic(path, data, perm)
}

// WriteFileAtomic writes data to a temp file beside path and renames it into
// place, so readers see the old or the new content, never a truncated file,
// and a failed write leaves the old file intact. A symlinked path keeps its
// link and the target is replaced, or created if the link is dangling.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if errors.Is(err, os.ErrNotExist) {
		path = resolveDanglingSymlink(path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	err = os.Rename(tmp.Name(), path)
	if IsWindows() {
		// Windows fails with ERROR_ACCESS_DENIED (5) or ERROR_SHARING_VIOLATION (32)
		// while another process, such as a concurrent ddev or an antivirus scanner,
		// has either file open, so retry briefly.
		var errno syscall.Errno
		deadline := time.Now().Add(time.Second)
		for errors.As(err, &errno) && (errno == 5 || errno == 32) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
			err = os.Rename(tmp.Name(), path)
		}
	}
	return err
}

// resolveDanglingSymlink follows path while it is a symlink and returns the
// final, missing target, so a dotfiles-managed link to a file that doesn't
// exist yet gets that file created instead of being replaced. A path that
// isn't a link is returned unchanged.
func resolveDanglingSymlink(path string) string {
	// Bound the hops like the kernel does, so a link loop can't spin forever.
	for range 40 {
		target, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(target) {
			// A relative target is relative to the link's real directory;
			// resolve that first so a ".." isn't cleaned away lexically.
			dir := filepath.Dir(path)
			if realDir, err := filepath.EvalSymlinks(dir); err == nil {
				dir = realDir
			}
			target = filepath.Join(dir, target)
		}
		path = target
	}
	return path
}
