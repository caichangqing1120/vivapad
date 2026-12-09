package updater

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
)

func mustRequest(t *testing.T, rawURL string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("http.NewRequest(%q): %v", rawURL, err)
	}
	return req
}

func TestProxyResolverEnvironmentPriorityAndTTLCache(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var osCalls atomic.Int32
	currentSystem := systemProxyConfig{
		httpsURL: mustParseURL(t, "http://127.0.0.1:6152"),
	}

	envURL := mustParseURL(t, "http://127.0.0.1:8888")
	useEnv := true
	var envErr error

	resolver := &proxyResolver{
		envProxy: func(req *http.Request) (*url.URL, error) {
			if envErr != nil {
				return nil, envErr
			}
			if useEnv {
				return cloneURL(envURL), nil
			}
			return nil, nil
		},
		loadSystem: func() systemProxyConfig {
			osCalls.Add(1)
			return currentSystem
		},
		now: func() time.Time { return now },
		ttl: 5 * time.Second,
	}

	// 1. Environment proxy takes strict priority without querying OS system proxy.
	got, err := resolver.proxyForRequest(mustRequest(t, "https://github.com/caichangqing1120/vivapad/releases/latest/download/latest.json"))
	if err != nil || got == nil || got.String() != "http://127.0.0.1:8888" {
		t.Fatalf("env proxy priority = (%v, %v), want http://127.0.0.1:8888", got, err)
	}
	if osCalls.Load() != 0 {
		t.Fatalf("OS proxy queried %d times when env proxy matched, want 0", osCalls.Load())
	}

	// 2. Environment proxy error propagates directly without querying OS system proxy.
	wantErr := errors.New("malformed HTTPS_PROXY")
	envErr = wantErr
	if got, err := resolver.proxyForRequest(mustRequest(t, "https://cnb.cool/latest.json")); !errors.Is(err, wantErr) || got != nil {
		t.Fatalf("env proxy error = (%v, %v), want %v", got, err, wantErr)
	}
	if osCalls.Load() != 0 {
		t.Fatalf("OS proxy queried on env error: %d", osCalls.Load())
	}
	envErr = nil

	// 3. When environment has no proxy, fall back to OS system proxy and cache for 5s.
	useEnv = false
	got, err = resolver.proxyForRequest(mustRequest(t, "https://cnb.cool/caichangqing1120/vivapad/-/releases/latest/download/latest.json"))
	if err != nil || got == nil || got.String() != "http://127.0.0.1:6152" {
		t.Fatalf("system proxy fallback = (%v, %v), want http://127.0.0.1:6152", got, err)
	}
	if osCalls.Load() != 1 {
		t.Fatalf("osCalls after first miss = %d, want 1", osCalls.Load())
	}

	// Within 5s TTL, changed system settings are not re-queried yet.
	currentSystem = systemProxyConfig{httpsURL: mustParseURL(t, "http://127.0.0.1:7890")}
	now = now.Add(4 * time.Second)
	got, err = resolver.proxyForRequest(mustRequest(t, "https://github.com/latest.json"))
	if err != nil || got == nil || got.String() != "http://127.0.0.1:6152" || osCalls.Load() != 1 {
		t.Fatalf("within TTL = (%v, %v), osCalls=%d; want cached 6152 and 1 call", got, err, osCalls.Load())
	}

	// After 5s TTL expires, OS proxy is refreshed automatically (including user toggling proxy port or turning it off).
	now = now.Add(2 * time.Second)
	got, err = resolver.proxyForRequest(mustRequest(t, "https://github.com/latest.json"))
	if err != nil || got == nil || got.String() != "http://127.0.0.1:7890" || osCalls.Load() != 2 {
		t.Fatalf("after TTL expiry = (%v, %v), osCalls=%d; want refreshed 7890 and 2 calls", got, err, osCalls.Load())
	}

	currentSystem = systemProxyConfig{}
	now = now.Add(6 * time.Second)
	got, err = resolver.proxyForRequest(mustRequest(t, "https://github.com/latest.json"))
	if err != nil || got != nil || osCalls.Load() != 3 {
		t.Fatalf("after disabling OS proxy = (%v, %v), osCalls=%d; want nil and 3 calls", got, err, osCalls.Load())
	}
}

func TestProxyLoopbackProtectionAndProtocolSelection(t *testing.T) {
	var osCalls atomic.Int32
	resolver := newProxyResolver(
		func(*http.Request) (*url.URL, error) { return nil, nil },
		func() systemProxyConfig {
			osCalls.Add(1)
			return systemProxyConfig{
				httpURL:  mustParseURL(t, "http://127.0.0.1:6152"),
				httpsURL: mustParseURL(t, "http://127.0.0.1:6154"),
				socksURL: mustParseURL(t, "socks5://127.0.0.1:6153"),
			}
		},
	)

	// Loopback hosts must NEVER use system proxy (protects local httptest servers) and need not even query OS.
	for _, rawURL := range []string{
		"https://localhost/latest.json",
		"https://localhost:8443/latest.json",
		"http://api.localhost:8080/health",
		"https://127.0.0.1:54321/latest.json",
		"https://127.0.1.9:9000/latest.json",
		"https://[::1]:54321/latest.json",
		"https://[::ffff:127.0.0.1]:54321/latest.json",
	} {
		got, err := resolver.proxyForRequest(mustRequest(t, rawURL))
		if err != nil || got != nil {
			t.Fatalf("loopback %q unexpectedly routed via proxy: (%v, %v)", rawURL, got, err)
		}
	}
	if osCalls.Load() != 0 {
		t.Fatalf("loopback checks triggered %d OS proxy queries, want 0", osCalls.Load())
	}

	// Protocol selection order:
	// 1) https -> httpsURL > httpURL > socksURL
	// 2) http  -> httpURL > socksURL (never httpsURL)
	full := systemProxyConfig{
		httpURL:  mustParseURL(t, "http://127.0.0.1:6152"),
		httpsURL: mustParseURL(t, "http://127.0.0.1:6154"),
		socksURL: mustParseURL(t, "socks5://127.0.0.1:6153"),
	}
	if got := full.proxyForScheme("https"); got == nil || got.String() != "http://127.0.0.1:6154" {
		t.Fatalf("https with all proxies = %v, want http://127.0.0.1:6154", got)
	}
	if got := full.proxyForScheme("http"); got == nil || got.String() != "http://127.0.0.1:6152" {
		t.Fatalf("http with all proxies = %v, want http://127.0.0.1:6152", got)
	}

	httpAndSocks := systemProxyConfig{
		httpURL:  mustParseURL(t, "http://127.0.0.1:6152"),
		socksURL: mustParseURL(t, "socks5://127.0.0.1:6153"),
	}
	if got := httpAndSocks.proxyForScheme("https"); got == nil || got.String() != "http://127.0.0.1:6152" {
		t.Fatalf("https fallback to http proxy = %v, want http://127.0.0.1:6152", got)
	}

	httpsAndSocks := systemProxyConfig{
		httpsURL: mustParseURL(t, "http://127.0.0.1:6154"),
		socksURL: mustParseURL(t, "socks5://127.0.0.1:6153"),
	}
	if got := httpsAndSocks.proxyForScheme("http"); got == nil || got.String() != "socks5://127.0.0.1:6153" {
		t.Fatalf("http when only https+socks set = %v, want socks5://127.0.0.1:6153", got)
	}

	socksOnly := systemProxyConfig{
		socksURL: mustParseURL(t, "socks5://127.0.0.1:6153"),
	}
	if got := socksOnly.proxyForScheme("https"); got == nil || got.String() != "socks5://127.0.0.1:6153" {
		t.Fatalf("https fallback to socks5 = %v, want socks5://127.0.0.1:6153", got)
	}
	if got := socksOnly.proxyForScheme("ftp"); got != nil {
		t.Fatalf("unsupported scheme ftp = %v, want nil", got)
	}
}

func TestParseDarwinScutilProxy(t *testing.T) {
	t.Run("active HTTP HTTPS SOCKS with exceptions", func(t *testing.T) {
		raw := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : .corp.example.com
    3 : ::1
  }
  ExcludeSimpleHostnames : 1
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 6152
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 6152
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 0
  ProxyAutoDiscoveryEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 6153
  SOCKSProxy : 127.0.0.1
}
`
		cfg := parseDarwinScutilProxy(raw)
		if cfg.httpURL == nil || cfg.httpURL.String() != "http://127.0.0.1:6152" {
			t.Fatalf("httpURL = %v, want http://127.0.0.1:6152", cfg.httpURL)
		}
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://127.0.0.1:6152" {
			t.Fatalf("httpsURL = %v, want http://127.0.0.1:6152", cfg.httpsURL)
		}
		if cfg.socksURL == nil || cfg.socksURL.String() != "socks5://127.0.0.1:6153" {
			t.Fatalf("socksURL = %v, want socks5://127.0.0.1:6153", cfg.socksURL)
		}
		if !cfg.excludeSimpleHostname {
			t.Fatal("expected excludeSimpleHostname = true")
		}
		for _, bypassed := range []string{"printer.local", "169.254.12.34", "git.corp.example.com", "corp.example.com", "intranet"} {
			if !cfg.shouldBypass(bypassed, "443") {
				t.Fatalf("expected %q to bypass darwin proxy", bypassed)
			}
		}
		for _, proxied := range []string{"github.com", "cnb.cool", "evilcorp.example.com.attacker.net", "169.253.1.1"} {
			if cfg.shouldBypass(proxied, "443") {
				t.Fatalf("expected %q NOT to bypass darwin proxy", proxied)
			}
		}
	})

	t.Run("disabled flags ignore retained host and port fields", func(t *testing.T) {
		raw := `<dictionary> {
  HTTPEnable : 0
  HTTPPort : 6152
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 0
  HTTPSPort : 6152
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 0
  SOCKSPort : 6153
  SOCKSProxy : 127.0.0.1
}
`
		cfg := parseDarwinScutilProxy(raw)
		if cfg.httpURL != nil || cfg.httpsURL != nil || cfg.socksURL != nil {
			t.Fatalf("disabled scutil config should produce nil URLs, got %+v", cfg)
		}
	})

	t.Run("IPv6 proxy host and nested unknown dictionary", func(t *testing.T) {
		raw := `<dictionary> {
  Scoped : <dictionary> {
    HTTPEnable : 1
    HTTPProxy : 10.0.0.1
    HTTPPort : 9999
  }
  HTTPSEnable : 1
  HTTPSProxy : 2001:db8::1
  HTTPSPort : 8443
  SOCKSEnable : 1
  SOCKSProxy : [::1]
  SOCKSPort : 1080
}
`
		cfg := parseDarwinScutilProxy(raw)
		if cfg.httpURL != nil {
			t.Fatalf("nested Scoped dictionary leaked into top-level httpURL: %v", cfg.httpURL)
		}
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://[2001:db8::1]:8443" {
			t.Fatalf("IPv6 httpsURL = %v, want http://[2001:db8::1]:8443", cfg.httpsURL)
		}
		if cfg.socksURL == nil || cfg.socksURL.String() != "socks5://[::1]:1080" {
			t.Fatalf("IPv6 socksURL = %v, want socks5://[::1]:1080", cfg.socksURL)
		}
	})
}

func TestParseWindowsProxySettings(t *testing.T) {
	t.Run("single host:port applies to HTTP and HTTPS", func(t *testing.T) {
		cfg := parseWindowsProxySettings(1, "127.0.0.1:7890", "localhost;127.*;10.*;192.168.*;*.contoso.com;<local>")
		if cfg.httpURL == nil || cfg.httpURL.String() != "http://127.0.0.1:7890" {
			t.Fatalf("httpURL = %v, want http://127.0.0.1:7890", cfg.httpURL)
		}
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://127.0.0.1:7890" {
			t.Fatalf("httpsURL = %v, want http://127.0.0.1:7890", cfg.httpsURL)
		}
		if !cfg.excludeSimpleHostname {
			t.Fatal("expected <local> to set excludeSimpleHostname")
		}
		for _, bypassed := range []string{"fileserver", "10.24.1.9", "192.168.1.50", "api.contoso.com"} {
			if !cfg.shouldBypass(bypassed, "443") {
				t.Fatalf("expected %q to bypass Windows proxy", bypassed)
			}
		}
		for _, proxied := range []string{"contoso.com", "badcontoso.com", "github.com", "8.8.8.8"} {
			if cfg.shouldBypass(proxied, "443") {
				t.Fatalf("expected %q NOT to bypass Windows proxy", proxied)
			}
		}
	})

	t.Run("per-protocol semicolon format", func(t *testing.T) {
		cfg := parseWindowsProxySettings(1, "http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892;ftp=127.0.0.1:7893", "*.internal;172.16.0.0/12")
		if cfg.httpURL == nil || cfg.httpURL.String() != "http://127.0.0.1:7890" {
			t.Fatalf("httpURL = %v", cfg.httpURL)
		}
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://127.0.0.1:7891" {
			t.Fatalf("httpsURL = %v", cfg.httpsURL)
		}
		if cfg.socksURL == nil || cfg.socksURL.String() != "socks5://127.0.0.1:7892" {
			t.Fatalf("socksURL = %v", cfg.socksURL)
		}
		if !cfg.shouldBypass("172.20.5.1", "443") || !cfg.shouldBypass("build.internal", "443") {
			t.Fatal("CIDR or *.internal bypass failed")
		}
	})

	t.Run("disabled or wildcard-all bypass", func(t *testing.T) {
		off := parseWindowsProxySettings(0, "127.0.0.1:7890", "")
		if off.httpURL != nil || off.httpsURL != nil || off.socksURL != nil {
			t.Fatalf("disabled Windows proxy returned URLs: %+v", off)
		}
		star := parseWindowsProxySettings(1, "[::1]:7890", "*")
		if star.httpsURL == nil || star.httpsURL.String() != "http://[::1]:7890" {
			t.Fatalf("IPv6 single Windows proxy = %v", star.httpsURL)
		}
		if !star.shouldBypass("github.com", "443") {
			t.Fatal("wildcard '*' in ProxyOverride should bypass all hosts")
		}
	})
}

func TestParseLinuxGSettingsProxy(t *testing.T) {
	t.Run("manual mode with http https socks and ignore-hosts", func(t *testing.T) {
		raw := `org.gnome.system.proxy autoconfig-url ''
org.gnome.system.proxy ignore-hosts ['localhost', '127.0.0.0/8', '::1', '10.0.0.0/8', '*.corp.lan', '.intra.org']
org.gnome.system.proxy mode 'manual'
org.gnome.system.proxy use-same-proxy false
org.gnome.system.proxy.http enabled false
org.gnome.system.proxy.http host '127.0.0.1'
org.gnome.system.proxy.http port 7890
org.gnome.system.proxy.https host '::1'
org.gnome.system.proxy.https port uint32 7891
org.gnome.system.proxy.socks host '127.0.0.1'
org.gnome.system.proxy.socks port 1080
`
		cfg := parseLinuxGSettingsProxy(raw)
		if cfg.httpURL == nil || cfg.httpURL.String() != "http://127.0.0.1:7890" {
			t.Fatalf("httpURL = %v, want http://127.0.0.1:7890", cfg.httpURL)
		}
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://[::1]:7891" {
			t.Fatalf("httpsURL = %v, want http://[::1]:7891", cfg.httpsURL)
		}
		if cfg.socksURL == nil || cfg.socksURL.String() != "socks5://127.0.0.1:1080" {
			t.Fatalf("socksURL = %v, want socks5://127.0.0.1:1080", cfg.socksURL)
		}
		for _, bypassed := range []string{"10.1.2.3", "nas.corp.lan", "intra.org", "wiki.intra.org"} {
			if !cfg.shouldBypass(bypassed, "443") {
				t.Fatalf("expected %q to bypass Linux proxy", bypassed)
			}
		}
		if cfg.shouldBypass("github.com", "443") || cfg.shouldBypass("cnb.cool", "443") {
			t.Fatal("github.com / cnb.cool must not bypass Linux proxy")
		}
	})

	t.Run("use-same-proxy populates https from http and non-manual modes disable proxy", func(t *testing.T) {
		same := `org.gnome.system.proxy mode 'manual'
org.gnome.system.proxy use-same-proxy true
org.gnome.system.proxy ignore-hosts @as []
org.gnome.system.proxy.http host '127.0.0.1'
org.gnome.system.proxy.http port 8080
org.gnome.system.proxy.https host ''
org.gnome.system.proxy.https port 0
`
		cfg := parseLinuxGSettingsProxy(same)
		if cfg.httpsURL == nil || cfg.httpsURL.String() != "http://127.0.0.1:8080" {
			t.Fatalf("use-same-proxy httpsURL = %v, want http://127.0.0.1:8080", cfg.httpsURL)
		}

		for _, mode := range []string{"'none'", "'auto'"} {
			off := parseLinuxGSettingsProxy("org.gnome.system.proxy mode " + mode + "\norg.gnome.system.proxy.http host '127.0.0.1'\norg.gnome.system.proxy.http port 8080\n")
			if off.httpURL != nil || off.httpsURL != nil || off.socksURL != nil {
				t.Fatalf("mode %s should disable proxy, got %+v", mode, off)
			}
		}
	})
}

func TestInvalidProxyPortsAndEndpointsIgnored(t *testing.T) {
	invalidHostPorts := []struct {
		host   string
		port   int
		scheme string
	}{
		{"127.0.0.1", 0, "http"},
		{"127.0.0.1", -1, "http"},
		{"127.0.0.1", 65536, "http"},
		{"127.0.0.1", 99999, "socks5"},
		{"", 6152, "http"},
		{"   ", 6152, "http"},
		{"bad:host:not:ipv6", 6152, "http"},
		{"ftp://127.0.0.1", 6152, "http"},
		{"127.0.0.1/evil", 6152, "http"},
	}
	for _, tc := range invalidHostPorts {
		if got := buildProxyHostPort(tc.host, tc.port, tc.scheme); got != nil {
			t.Fatalf("buildProxyHostPort(%q, %d, %q) = %v, want nil", tc.host, tc.port, tc.scheme, got)
		}
	}

	for _, raw := range []string{
		"",
		"127.0.0.1",
		"127.0.0.1:0",
		"127.0.0.1:65536",
		"127.0.0.1:abc",
		"::1:7890",
		"gopher://127.0.0.1:7890",
		"http://127.0.0.1:7890/unexpected-path",
	} {
		if got := parseProxyEndpoint(raw, "http"); got != nil {
			t.Fatalf("parseProxyEndpoint(%q) = %v, want nil", raw, got)
		}
	}
}

func TestNewStreamingHTTPClientForwardsHTTPSThroughSystemProxy(t *testing.T) {
	// Upstream HTTPS server serving a feed endpoint and a downgrade redirect check.
	tlsOrigin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"1.1.5","via":"origin"}`))
		case "/downgrade":
			http.Redirect(w, r, "http://evil.example.invalid/pwned", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	tlsOrigin.TLS = &tls.Config{
		ServerName: "feed.vivapad.invalid",
	}
	tlsOrigin.StartTLS()
	t.Cleanup(tlsOrigin.Close)

	originAddr := tlsOrigin.Listener.Addr().String()

	// Local HTTP CONNECT proxy standing in for macOS/Windows/Linux system proxy (e.g. 127.0.0.1:6152).
	var connectHits atomic.Int32
	var lastConnectHost atomic.Value
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "expected CONNECT", http.StatusMethodNotAllowed)
			return
		}
		connectHits.Add(1)
		lastConnectHost.Store(r.Host)

		upstream, err := net.DialTimeout("tcp", originAddr, 2*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			upstream.Close()
			http.Error(w, "hijack unsupported", http.StatusInternalServerError)
			return
		}
		clientConn, buf, err := hj.Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		if n := buf.Reader.Buffered(); n > 0 {
			buffered, _ := buf.Peek(n)
			_, _ = upstream.Write(buffered)
		}
		go func() {
			defer upstream.Close()
			defer clientConn.Close()
			_, _ = io.Copy(upstream, clientConn)
		}()
		_, _ = io.Copy(clientConn, upstream)
	}))
	t.Cleanup(proxyServer.Close)

	proxyHost, proxyPortStr, err := net.SplitHostPort(strings.TrimPrefix(proxyServer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	proxyPort, err := strconv.Atoi(proxyPortStr)
	if err != nil {
		t.Fatal(err)
	}

	// Temporarily replace defaultProxyResolver to simulate a GUI process with NO proxy env vars
	// and an active system proxy at proxyServer.
	origResolver := defaultProxyResolver
	defaultProxyResolver = newProxyResolver(
		func(*http.Request) (*url.URL, error) { return nil, nil },
		func() systemProxyConfig {
			return parseDarwinScutilProxy(
				"<dictionary> {\n  HTTPSEnable : 1\n  HTTPSProxy : " + proxyHost + "\n  HTTPSPort : " + strconv.Itoa(proxyPort) + "\n}\n",
			)
		},
	)
	t.Cleanup(func() {
		defaultProxyResolver = origResolver
	})

	client := newStreamingHTTPClient()
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil || tr.Proxy == nil {
		t.Fatalf("newStreamingHTTPClient transport missing Proxy func: %#v", client.Transport)
	}
	pool := x509.NewCertPool()
	pool.AddCert(tlsOrigin.Certificate())
	tr.TLSClientConfig = &tls.Config{
		RootCAs:            pool,
		InsecureSkipVerify: true, // httptest cert SAN is 127.0.0.1 while request host is feed.vivapad.invalid
	}

	// 1. Non-loopback HTTPS request succeeds via HTTP CONNECT system proxy without local DNS resolution.
	resp, err := client.Get("https://feed.vivapad.invalid/latest.json")
	if err != nil {
		t.Fatalf("HTTPS request via system proxy failed: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"1.1.5"`) {
		t.Fatalf("unexpected proxied response: status=%d body=%q err=%v", resp.StatusCode, body, err)
	}
	if connectHits.Load() != 1 || lastConnectHost.Load() != "feed.vivapad.invalid:443" {
		t.Fatalf("CONNECT hits=%d host=%v, want 1 and feed.vivapad.invalid:443", connectHits.Load(), lastConnectHost.Load())
	}

	// 2. checkHTTPSRedirect still blocks HTTPS -> HTTP downgrade redirects over the proxy tunnel.
	if _, err := client.Get("https://feed.vivapad.invalid/downgrade"); err == nil || !errors.Is(err, update.ErrInsecureURL) {
		t.Fatalf("expected ErrInsecureURL on proxied HTTPS->HTTP redirect, got %v", err)
	}

	// 3. Loopback requests (127.0.0.1 httptest server) bypass the system proxy completely.
	beforeHits := connectHits.Load()
	loopResp, err := client.Get(tlsOrigin.URL + "/latest.json")
	if err != nil {
		t.Fatalf("direct loopback request failed: %v", err)
	}
	loopResp.Body.Close()
	if connectHits.Load() != beforeHits {
		t.Fatalf("loopback request unexpectedly went through system proxy: hits %d -> %d", beforeHits, connectHits.Load())
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return u
}
