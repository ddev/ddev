package netutil_test

import (
	"errors"
	"io"
	"net"
	"strconv"
	"testing"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/netutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/stretchr/testify/require"
)

// listenFreePorts finds n consecutive free ports on 127.0.0.1 and returns the first.
func listenFreePorts(t *testing.T, n int) int {
	for start := 23000; start < 29000; start += n {
		ok := true
		for p := start; p < start+n; p++ {
			if !netutil.IsHostPortFree("127.0.0.1", p) {
				ok = false
				break
			}
		}
		if ok {
			return start
		}
	}
	t.Fatalf("no %d consecutive free ports found", n)
	return 0
}

func TestIsHostPortFree(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	port := l.Addr().(*net.TCPAddr).Port

	require.False(t, netutil.IsHostPortFree("127.0.0.1", port))
	require.NoError(t, l.Close())
	require.True(t, netutil.IsHostPortFree("127.0.0.1", port))
}

func TestIsPortUnreachable(t *testing.T) {
	if dockerIP, err := dockerutil.GetDockerIP(); err != nil || !net.ParseIP(dockerIP).IsLoopback() {
		t.Skip("Skipping: IsPortUnreachable only checks a loopback Docker IP")
	}
	// serve starts a listener that handles each connection with handle and returns its port
	serve := func(handle func(c *net.TCPConn)) (*net.TCPListener, string) {
		l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		require.NoError(t, err)
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.AcceptTCP()
				if err != nil {
					return
				}
				handle(c)
			}
		}()
		return l, strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	}

	answering, port := serve(func(c *net.TCPConn) {
		_, _ = c.Read(make([]byte, 64))
		_, _ = c.Write([]byte("HTTP/1.0 404 Not Found\r\n\r\n"))
		_ = c.Close()
	})
	require.False(t, netutil.IsPortUnreachable(port))
	require.NoError(t, answering.Close())
	require.True(t, netutil.IsPortUnreachable(port), "refused")

	_, port = serve(func(c *net.TCPConn) {
		_ = c.SetLinger(0)
		_ = c.Close()
	})
	require.True(t, netutil.IsPortUnreachable(port), "reset")

	_, port = serve(func(c *net.TCPConn) {
		_, _ = c.Read(make([]byte, 64))
		_ = c.Close()
	})
	require.True(t, netutil.IsPortUnreachable(port), "closed without answering")

	_, port = serve(func(c *net.TCPConn) {
		_, _ = io.Copy(io.Discard, c)
		_ = c.Close()
	})
	require.True(t, netutil.IsPortUnreachable(port), "never answered")
}

func TestAllocateHostPort(t *testing.T) {
	start := listenFreePorts(t, 3)

	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(start))
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })

	skipLast := func(port string) bool { return port == strconv.Itoa(start+2) }
	for range 20 {
		require.Equal(t, strconv.Itoa(start+1), netutil.AllocateHostPort("127.0.0.1", start, start+2, skipLast))
	}

	skipAll := func(port string) bool { return port != strconv.Itoa(start) }
	require.Equal(t, "", netutil.AllocateHostPort("127.0.0.1", start, start+2, skipAll), "the only unskipped port is in use")

	// 192.0.2.1 is reserved for documentation, so it is never a local address.
	require.Equal(t, "", netutil.AllocateHostPort("192.0.2.1", start, start+2, nil))
}

func TestIsHostPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	port := l.Addr().(*net.TCPAddr).Port

	inUse, checked := netutil.IsHostPortInUse("127.0.0.1", port)
	require.True(t, checked)
	require.True(t, inUse)

	require.NoError(t, l.Close())
	inUse, checked = netutil.IsHostPortInUse("127.0.0.1", port)
	require.True(t, checked)
	require.False(t, inUse)

	// 192.0.2.1 is TEST-NET-1, never assigned locally, so the bind fails with EADDRNOTAVAIL.
	inUse, checked = netutil.IsHostPortInUse("192.0.2.1", port)
	require.False(t, checked)
	require.False(t, inUse)
}

func TestBindErrorPort(t *testing.T) {
	for msg, want := range map[string]string{
		"failed to bind host port 0.0.0.0:443/tcp: address already in use":                                              "443",
		"failed to bind host port [::]:8443/tcp: address already in use":                                                "8443",
		"Bind for 127.0.0.1:80 failed: port is already allocated":                                                       "80",
		"Error response from daemon: Bind for 0.0.0.0:33000 failed: port is...":                                         "33000",
		"error while calling RootlessKit PortManager.AddPort(): listen tcp4 0.0.0.0:8443: bind: address already in use": "8443",
		"rootlessport listen tcp 0.0.0.0:8443: bind: address already in use":                                            "8443",
		"listen tcp6 [::]:443: bind: address already in use":                                                            "443",
	} {
		port, ok := netutil.BindErrorPort(errors.New(msg))
		require.True(t, ok, msg)
		require.Equal(t, want, port, msg)
	}
	_, ok := netutil.BindErrorPort(errors.New("no such container"))
	require.False(t, ok)
	_, ok = netutil.BindErrorPort(nil)
	require.False(t, ok)
}

func TestDescribePortHolders(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	// The client end has the port only as its remote address, so it must not be listed.
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	clientPort := strconv.Itoa(conn.LocalAddr().(*net.TCPAddr).Port)

	out := netutil.DescribePortHolders(port)
	t.Log(out)
	require.Contains(t, out, "127.0.0.1:"+port)
	require.NotContains(t, out, "127.0.0.1:"+clientPort+"->")
	if !nodeps.IsMacOS() {
		require.NotRegexp(t, `127\.0\.0\.1:`+clientPort+`\s+127\.0\.0\.1:`+port+`\b`, out)
	}
}

func TestIsListeningOnAnyAddress(t *testing.T) {
	if !nodeps.IsLinux() {
		t.Skip("Reads /proc/net/tcp, which only Linux has")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	port := l.Addr().(*net.TCPAddr).Port

	listening, ok := netutil.IsListeningOnAnyAddress(port)
	require.True(t, ok)
	require.True(t, listening)

	require.NoError(t, l.Close())
	listening, ok = netutil.IsListeningOnAnyAddress(port)
	require.True(t, ok)
	require.False(t, listening)
}
