package netutil

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
)

// IsPortActive checks to see if the given port on Docker IP is answering.
func IsPortActive(port string) bool {
	dialTimeout := 1 * time.Second

	dockerIP, err := dockerutil.GetDockerIP()
	if err != nil {
		util.Warning("Failed to get Docker IP address: %v", err)
		return false
	}

	// Skip port check for remote Docker hosts (non-local IPs)
	// Remote IPs may cause timeouts and false positives
	if parsedIP := net.ParseIP(dockerIP); parsedIP != nil && !parsedIP.IsLoopback() {
		localIPs, _ := GetLocalIPs()
		if !slices.Contains(localIPs, dockerIP) {
			util.Verbose("Skipping port check for remote Docker host %s:%s", dockerIP, port)
			return false
		}
	}

	util.Verbose("Checking if port %s is active", port)
	conn, err := net.DialTimeout("tcp", dockerIP+":"+port, dialTimeout)

	// If we were able to connect, something is listening on the port.
	if err == nil {
		_ = conn.Close()
		return true
	}

	// In WSL2 mirrored mode, when we test an unused port, we just get a timeout
	// Assume that the port is available (not active) in that situation.
	// This seems to be caused by https://github.com/microsoft/WSL/issues/10855
	// We don't have a way to know whether WSL2 in mirrored mode, but
	// we use the longer timeout in WSL2 and assume that timeout is unoccupied.
	if nodeps.IsWSL2() {
		if err, ok := err.(net.Error); ok && err.Timeout() {
			util.Debug("In WSL2 and port %s is probably not active; timeout", port)
			return false
		}
	}

	if isConnRefused(err) {
		util.Verbose("port %s shows connection refused so not active", port)
		return false
	}
	// Otherwise, hmm, something else happened. It's not a fatal but can be reported.
	util.Warning("Unable to properly check port status for %s:%s: err=%v", dockerIP, port, err)
	return false
}

// IsPortUnreachable reports whether an HTTP port on a loopback Docker IP is
// unreachable: the connection is refused, or it is accepted and then closed,
// reset or left without any response, as Docker Desktop's port forwarding does
// when its target is stale. It returns false for anything less certain, such as
// a connect timeout or a Docker host that isn't on loopback.
func IsPortUnreachable(port string) bool {
	dockerIP, err := dockerutil.GetDockerIP()
	if parsedIP := net.ParseIP(dockerIP); err != nil || parsedIP == nil || !parsedIP.IsLoopback() {
		return false
	}
	return isHTTPPortUnreachable(net.JoinHostPort(dockerIP, port))
}

// isHTTPPortUnreachable sends a minimal HTTP request to addr. Any response byte,
// even an HTTP error or a plaintext rejection from a TLS port, means reachable.
func isHTTPPortUnreachable(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		// Linux can report a reset from connect when it arrives right after the handshake.
		return isConnRefused(err) || isConnDropped(err)
	}
	defer util.CheckClose(conn)
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = conn.Write([]byte("GET / HTTP/1.0\r\n\r\n")); err != nil {
		return isConnDropped(err)
	}
	// Docker Desktop can take several seconds to drop a connection when nothing
	// has the stale target's address, so a timeout here counts too.
	n, err := conn.Read(make([]byte, 1))
	return n == 0 && (isConnDropped(err) || errors.Is(err, os.ErrDeadlineExceeded))
}

// isConnDropped reports whether err is a closed or reset connection.
func isConnDropped(err error) bool {
	// Windows reports WSAECONNRESET (10054) rather than ECONNRESET.
	return errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.Errno(10054))
}

// isConnRefused reports whether err is a refused connection.
func isConnRefused(err error) bool {
	// Windows reports WSAECONNREFUSED (10061) rather than ECONNREFUSED.
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061))
}

// HasLocalIP returns true if at least one of the provided IP addresses is
// assigned to the local computer
func HasLocalIP(ipAddresses []net.IP) bool {
	dockerIP, err := dockerutil.GetDockerIP()

	if err != nil {
		util.Warning("Failed to get Docker IP address: %v", err)
		return false
	}

	for _, ipAddress := range ipAddresses {
		if ipAddress.String() == dockerIP {
			return true
		}
	}

	localIPs, err := GetLocalIPs()

	if err != nil {
		util.Warning("Failed to get local IPs: %v", err)
		return false
	}

	// Check if the parsed IP address is local using slices.Contains
	for _, ipAddress := range ipAddresses {
		if slices.Contains(localIPs, ipAddress.String()) {
			return true
		}
	}
	return false
}

// GetLocalIPs returns IP addresses associated with the machine
func GetLocalIPs() ([]string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}

	var localIPs []string
	for _, addr := range addrs {
		switch v := addr.(type) {
		case *net.IPNet:
			if v.IP.IsLoopback() || v.IP.To4() == nil {
				continue
			}
			localIPs = append(localIPs, v.IP.String())
		case *net.IPAddr:
			if v.IP.IsLoopback() || v.IP.To4() == nil {
				continue
			}
			localIPs = append(localIPs, v.IP.String())
		}
	}

	return localIPs, nil
}

// BaseURLFromFullURL returns the base url (http://hostname.example.com) from a URL, without port
func BaseURLFromFullURL(fullURL string) string {
	parsedURL, err := url.Parse(fullURL)
	if err != nil {
		return ""
	}
	baseURL := fmt.Sprintf("%s://%s", parsedURL.Scheme, parsedURL.Hostname())
	return baseURL
}

// NormalizeURL removes the port from a URL if it is the default port for the scheme
func NormalizeURL(rawURL string) string {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		util.Warning("Failed to parse URL %s: %v", rawURL, err)
		return ""
	}

	if (parsedURL.Scheme == "http" && parsedURL.Port() == "80") ||
		(parsedURL.Scheme == "https" && parsedURL.Port() == "443") {
		parsedURL.Host = strings.TrimSuffix(parsedURL.Host, ":"+parsedURL.Port())
	}

	return parsedURL.String()
}

// IsHostPortFree reports whether a TCP listener can bind ip:port right now.
// It binds instead of dialing, so on Linux it also catches a port held by a
// socket that isn't listening, such as the local end of an outgoing connection.
func IsHostPortFree(ip string, port int) bool {
	inUse, checked := IsHostPortInUse(ip, port)
	return checked && !inUse
}

// IsHostPortInUse binds ip:port and reports whether it failed because another
// socket holds the address. checked is false when the bind failed for another
// reason, such as a non-root user binding a privileged port on Linux, which
// says nothing about whether the port is taken.
func IsHostPortInUse(ip string, port int) (inUse bool, checked bool) {
	l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err == nil {
		_ = l.Close()
		return false, true
	}
	if isAddrInUse(err) {
		return true, true
	}
	util.Debug("IsHostPortInUse: unable to check %s:%d: %v", ip, port, err)
	return false, false
}

// isAddrInUse reports whether err is an address-in-use error.
func isAddrInUse(err error) bool {
	// Windows reports WSAEADDRINUSE (10048) rather than EADDRINUSE.
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.Errno(10048))
}

var bindErrorPortRegex = regexp.MustCompile(`(?:bind host port|Bind for|listen tcp[46]?) \S*:(\d+)`)

// BindErrorPort returns the host port in a Docker or Podman port-binding error,
// such as "failed to bind host port 0.0.0.0:443/tcp: address already in use",
// "Bind for 127.0.0.1:443 failed: port is already allocated", or rootless
// "rootlessport listen tcp 0.0.0.0:8443: bind: address already in use".
func BindErrorPort(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	m := bindErrorPortRegex.FindStringSubmatch(err.Error())
	if m == nil {
		return "", false
	}
	return m[1], true
}

// IsListeningOnAnyAddress reports whether a TCP socket on any local address
// listens on port, from /proc/net/tcp and /proc/net/tcp6. It makes no network
// calls, so nothing can time out. ok is false where those files can't be read.
func IsListeningOnAnyAddress(port int) (listening bool, ok bool) {
	want := fmt.Sprintf(":%04X", port)
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		ok = true
		for line := range strings.Lines(string(data)) {
			// Fields: sl local_address rem_address st ..., where st 0A is LISTEN.
			fields := strings.Fields(line)
			if len(fields) > 3 && strings.HasSuffix(fields[1], want) && fields[3] == "0A" {
				return true, true
			}
		}
	}
	return false, ok
}

// DescribePortHolders lists the host's TCP sockets whose local address uses
// port, in any state, with their processes where the user may see them. It is
// for diagnostics only and returns an explanation when no tool is available.
func DescribePortHolders(port string) string {
	var out []byte
	var err error
	suffix := ":" + port
	switch {
	case nodeps.IsWindows():
		out, err = exec.HostCommand("netstat", "-ano", "-p", "TCP").CombinedOutput()
		// Columns: Proto, Local Address, Foreign Address, State, PID.
		out = filterLines(out, func(fields []string) bool {
			return len(fields) > 1 && strings.HasSuffix(fields[1], suffix)
		})
	case nodeps.IsLinux():
		// A Homebrew or BusyBox ss takes other filters, so use iproute2's.
		ss := firstExistingPath("/usr/sbin/ss", "/sbin/ss", "/usr/bin/ss", "/bin/ss")
		if ss == "" {
			return "unable to list sockets: ss not found"
		}
		out, err = exec.HostCommand(ss, "-tanp", "sport = "+suffix).CombinedOutput()
	default:
		lsof := firstExistingPath("/usr/sbin/lsof", "/usr/bin/lsof")
		if lsof == "" {
			return "unable to list sockets: lsof not found"
		}
		out, err = exec.HostCommand(lsof, "-nP", "-iTCP"+suffix).CombinedOutput()
		// -i matches either end, so keep the header and lines whose NAME,
		// the field after "TCP", has the port before any "->".
		header := true
		out = filterLines(out, func(fields []string) bool {
			if header {
				header = false
				return true
			}
			i := slices.Index(fields, "TCP")
			if i < 0 || i+1 >= len(fields) {
				return false
			}
			local, _, _ := strings.Cut(fields[i+1], "->")
			return strings.HasSuffix(local, suffix)
		})
	}
	if err != nil && len(out) == 0 {
		return fmt.Sprintf("unable to list sockets on port %s: %v", port, err)
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return fmt.Sprintf("no sockets found on port %s", port)
	}
	return strings.TrimRight(string(out), "\r\n")
}

// filterLines keeps the lines of out whose whitespace-separated fields pass keep.
func filterLines(out []byte, keep func(fields []string) bool) []byte {
	var lines []string
	for line := range strings.Lines(string(out)) {
		if keep(strings.Fields(line)) {
			lines = append(lines, strings.TrimRight(line, "\r\n"))
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// firstExistingPath returns the first of paths that exists, or "".
func firstExistingPath(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// AllocateHostPort returns a port in [minPort, maxPort] that is free on ip and
// not rejected by skip, scanning from a random offset so concurrent callers are
// unlikely to try the same port first. It returns "" when ip can't be bound
// locally (for example a remote Docker host), or when no port qualifies.
func AllocateHostPort(ip string, minPort, maxPort int, skip func(port string) bool) string {
	if !IsHostPortFree(ip, 0) {
		util.Debug("AllocateHostPort: unable to bind %s locally, not choosing a host port", ip)
		return ""
	}
	size := maxPort - minPort + 1
	start := rand.IntN(size)
	for i := range size {
		port := minPort + (start+i)%size
		portStr := strconv.Itoa(port)
		if skip != nil && skip(portStr) {
			continue
		}
		if IsHostPortFree(ip, port) {
			return portStr
		}
	}
	return ""
}
