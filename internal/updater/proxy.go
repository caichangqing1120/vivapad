package updater

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const systemProxyCacheTTL = 5 * time.Second

type systemProxyConfig struct {
	httpURL               *url.URL
	httpsURL              *url.URL
	socksURL              *url.URL
	exceptions            []string
	excludeSimpleHostname bool
}

type proxyResolver struct {
	envProxy   func(*http.Request) (*url.URL, error)
	loadSystem func() systemProxyConfig
	now        func() time.Time
	ttl        time.Duration

	mu        sync.Mutex
	cached    systemProxyConfig
	expiresAt time.Time
}

func newProxyResolver(
	envProxy func(*http.Request) (*url.URL, error),
	loadSystem func() systemProxyConfig,
) *proxyResolver {
	return &proxyResolver{
		envProxy:   envProxy,
		loadSystem: loadSystem,
		now:        time.Now,
		ttl:        systemProxyCacheTTL,
	}
}

var defaultProxyResolver = newProxyResolver(http.ProxyFromEnvironment, loadSystemProxyConfig)

func proxyForRequest(req *http.Request) (*url.URL, error) {
	return defaultProxyResolver.proxyForRequest(req)
}

func (r *proxyResolver) proxyForRequest(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if r.envProxy != nil {
		if u, err := r.envProxy(req); u != nil || err != nil {
			return u, err
		}
	}
	host := strings.TrimSpace(req.URL.Hostname())
	if host == "" || isLoopbackHost(host) {
		return nil, nil
	}
	cfg := r.systemConfig()
	if cfg.shouldBypass(host, effectiveURLPort(req.URL)) {
		return nil, nil
	}
	return cfg.proxyForScheme(req.URL.Scheme), nil
}

func (r *proxyResolver) systemConfig() systemProxyConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.now != nil {
		now = r.now()
	}
	if !r.expiresAt.IsZero() && now.Before(r.expiresAt) {
		return r.cached
	}
	var cfg systemProxyConfig
	if r.loadSystem != nil {
		cfg = r.loadSystem()
	}
	ttl := r.ttl
	if ttl <= 0 {
		ttl = systemProxyCacheTTL
	}
	r.cached = cfg
	r.expiresAt = now.Add(ttl)
	return cfg
}

func (cfg systemProxyConfig) proxyForScheme(scheme string) *url.URL {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "https":
		if cfg.httpsURL != nil {
			return cloneURL(cfg.httpsURL)
		}
		if cfg.httpURL != nil {
			return cloneURL(cfg.httpURL)
		}
		if cfg.socksURL != nil {
			return cloneURL(cfg.socksURL)
		}
	case "http":
		if cfg.httpURL != nil {
			return cloneURL(cfg.httpURL)
		}
		if cfg.socksURL != nil {
			return cloneURL(cfg.socksURL)
		}
	}
	return nil
}

func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	copied := *u
	return &copied
}

func effectiveURLPort(u *url.URL) string {
	if u == nil {
		return ""
	}
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func stripIPv6Zone(s string) string {
	if idx := strings.IndexByte(s, '%'); idx >= 0 {
		return s[:idx]
	}
	return s
}

func parseHostAddr(host string) (netip.Addr, bool) {
	cleaned := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(host), "]"), "[")
	if cleaned == "" {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(stripIPv6Zone(cleaned))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if addr, ok := parseHostAddr(h); ok {
		return addr.IsLoopback()
	}
	return false
}

func (cfg systemProxyConfig) shouldBypass(rawHost, reqPort string) bool {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rawHost), "."))
	if host == "" || isLoopbackHost(host) {
		return true
	}
	hostAddr, hasIP := parseHostAddr(host)
	if cfg.excludeSimpleHostname && !hasIP && !strings.Contains(host, ".") {
		return true
	}
	for _, rawPattern := range cfg.exceptions {
		if matchProxyBypassPattern(rawPattern, host, reqPort, hostAddr, hasIP) {
			return true
		}
	}
	return false
}

func matchProxyBypassPattern(rawPattern, host, reqPort string, hostAddr netip.Addr, hasIP bool) bool {
	pat := strings.ToLower(strings.TrimSpace(rawPattern))
	pat = strings.Trim(pat, `"'`)
	if pat == "" {
		return false
	}
	if pat == "*" || pat == "*.*" {
		return true
	}
	if pat == "<local>" {
		return !hasIP && !strings.Contains(host, ".")
	}
	if prefix, ok := parseBypassCIDR(pat); ok {
		return hasIP && prefix.Contains(hostAddr)
	}

	patHost, patPort := splitBypassHostPort(pat)
	if patPort != "" && patPort != "*" && reqPort != "" && patPort != reqPort {
		return false
	}
	patHost = strings.TrimSuffix(patHost, ".")
	if patHost == "" {
		return false
	}
	if patHost == "*" || patHost == "*.*" {
		return true
	}
	if patAddr, ok := parseHostAddr(patHost); ok {
		return hasIP && hostAddr == patAddr
	}
	if strings.HasPrefix(patHost, "*.") && !strings.Contains(patHost[2:], "*") {
		domain := patHost[2:]
		return domain != "" && strings.HasSuffix(host, "."+domain)
	}
	if strings.HasPrefix(patHost, ".") && !strings.Contains(patHost[1:], "*") {
		domain := patHost[1:]
		return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
	}
	if strings.Contains(patHost, "*") {
		return wildcardMatch(patHost, host)
	}
	return host == patHost
}

func splitBypassHostPort(pat string) (host, port string) {
	if strings.HasPrefix(pat, "[") {
		if h, p, err := net.SplitHostPort(pat); err == nil {
			return h, p
		}
		return strings.Trim(pat, "[]"), ""
	}
	if strings.Count(pat, ":") == 1 {
		h, p, _ := strings.Cut(pat, ":")
		return h, p
	}
	return pat, ""
}

func parseBypassCIDR(pat string) (netip.Prefix, bool) {
	if !strings.Contains(pat, "/") {
		return netip.Prefix{}, false
	}
	if prefix, err := netip.ParsePrefix(pat); err == nil {
		return prefix.Masked(), true
	}
	// Support shorthand IPv4 CIDR entries like macOS's built-in "169.254/16".
	ipPart, bitsPart, ok := strings.Cut(pat, "/")
	if !ok || ipPart == "" || bitsPart == "" {
		return netip.Prefix{}, false
	}
	for _, r := range ipPart {
		if (r < '0' || r > '9') && r != '.' {
			return netip.Prefix{}, false
		}
	}
	dots := strings.Count(ipPart, ".")
	if dots >= 0 && dots < 3 && !strings.HasSuffix(ipPart, ".") {
		padded := ipPart + strings.Repeat(".0", 3-dots)
		if prefix, err := netip.ParsePrefix(padded + "/" + bitsPart); err == nil {
			return prefix.Masked(), true
		}
	}
	return netip.Prefix{}, false
}

func wildcardMatch(pattern, s string) bool {
	pIdx, sIdx := 0, 0
	starIdx, matchIdx := -1, 0
	for sIdx < len(s) {
		if pIdx < len(pattern) && pattern[pIdx] == s[sIdx] {
			pIdx++
			sIdx++
		} else if pIdx < len(pattern) && pattern[pIdx] == '*' {
			starIdx = pIdx
			matchIdx = sIdx
			pIdx++
		} else if starIdx != -1 {
			pIdx = starIdx + 1
			matchIdx++
			sIdx = matchIdx
		} else {
			return false
		}
	}
	for pIdx < len(pattern) && pattern[pIdx] == '*' {
		pIdx++
	}
	return pIdx == len(pattern)
}

func buildProxyHostPort(host string, port int, defaultScheme string) *url.URL {
	host = strings.TrimSpace(host)
	if host == "" || port < 1 || port > 65535 {
		return nil
	}
	scheme := defaultScheme
	if idx := strings.Index(host, "://"); idx >= 0 {
		scheme = host[:idx]
		host = strings.TrimSuffix(strings.TrimSpace(host[idx+3:]), "/")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" {
		return nil
	}
	if strings.Contains(host, ":") {
		if _, ok := parseHostAddr(host); !ok {
			return nil
		}
	}
	return parseProxyEndpoint(scheme+"://"+net.JoinHostPort(host, strconv.Itoa(port)), defaultScheme)
}

func parseProxyEndpoint(raw, defaultScheme string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	scheme := strings.ToLower(strings.TrimSpace(defaultScheme))
	rest := raw
	if idx := strings.Index(raw, "://"); idx >= 0 {
		scheme = strings.ToLower(strings.TrimSpace(raw[:idx]))
		rest = raw[idx+3:]
	}
	switch scheme {
	case "socks":
		scheme = "socks5"
	case "http", "https", "socks5", "socks5h":
	default:
		return nil
	}
	rest = strings.TrimSuffix(strings.TrimSpace(rest), "/")
	if rest == "" || strings.ContainsAny(rest, "/\\?# \t\r\n") {
		return nil
	}
	parsed, err := url.Parse(scheme + "://" + rest)
	if err != nil || parsed.Host == "" {
		return nil
	}
	host, portStr, err := net.SplitHostPort(parsed.Host)
	if err != nil || host == "" || portStr == "" || strings.ContainsAny(host, "[] \t\r\n/\\?#@") {
		return nil
	}
	if strings.Contains(host, ":") {
		if _, ok := parseHostAddr(host); !ok {
			return nil
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil
	}
	return &url.URL{
		Scheme: scheme,
		User:   parsed.User,
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}
}

// parseDarwinScutilProxy parses the output of `/usr/sbin/scutil --proxy`.
func parseDarwinScutilProxy(output string) systemProxyConfig {
	var (
		cfg         systemProxyConfig
		httpEnable  bool
		httpHost    string
		httpPort    int
		httpsEnable bool
		httpsHost   string
		httpsPort   int
		socksEnable bool
		socksHost   string
		socksPort   int

		inExceptions  bool
		nestedIgnored int
	)

	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "<dictionary>") {
			continue
		}
		if line == "}" {
			if nestedIgnored > 0 {
				nestedIgnored--
			} else if inExceptions {
				inExceptions = false
			}
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)

		if nestedIgnored > 0 {
			if strings.HasSuffix(val, "{") {
				nestedIgnored++
			}
			continue
		}
		if inExceptions {
			if strings.HasSuffix(val, "{") {
				nestedIgnored++
				continue
			}
			if item := strings.Trim(val, `"'`); item != "" {
				cfg.exceptions = append(cfg.exceptions, item)
			}
			continue
		}
		if strings.HasSuffix(val, "{") {
			if key == "ExceptionsList" {
				inExceptions = true
			} else {
				nestedIgnored++
			}
			continue
		}

		val = strings.Trim(val, `"'`)
		switch key {
		case "HTTPEnable":
			httpEnable = parseScutilBool(val)
		case "HTTPProxy":
			httpHost = val
		case "HTTPPort":
			httpPort, _ = strconv.Atoi(val)
		case "HTTPSEnable":
			httpsEnable = parseScutilBool(val)
		case "HTTPSProxy":
			httpsHost = val
		case "HTTPSPort":
			httpsPort, _ = strconv.Atoi(val)
		case "SOCKSEnable":
			socksEnable = parseScutilBool(val)
		case "SOCKSProxy":
			socksHost = val
		case "SOCKSPort":
			socksPort, _ = strconv.Atoi(val)
		case "ExcludeSimpleHostnames":
			cfg.excludeSimpleHostname = parseScutilBool(val)
		}
	}

	if httpEnable {
		cfg.httpURL = buildProxyHostPort(httpHost, httpPort, "http")
	}
	if httpsEnable {
		cfg.httpsURL = buildProxyHostPort(httpsHost, httpsPort, "http")
	}
	if socksEnable {
		cfg.socksURL = buildProxyHostPort(socksHost, socksPort, "socks5")
	}
	return cfg
}

func parseScutilBool(val string) bool {
	return val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, "yes")
}

// parseWindowsProxySettings parses HKCU Internet Settings values (ProxyEnable, ProxyServer, ProxyOverride).
func parseWindowsProxySettings(proxyEnable uint64, proxyServer, proxyOverride string) systemProxyConfig {
	var cfg systemProxyConfig
	if proxyEnable == 0 {
		return cfg
	}
	proxyServer = strings.TrimSpace(proxyServer)
	if proxyServer == "" {
		return cfg
	}

	entries := strings.FieldsFunc(proxyServer, func(r rune) bool {
		return r == ';' || unicode.IsSpace(r)
	})
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		eqIdx := strings.IndexByte(entry, '=')
		schemeIdx := strings.Index(entry, "://")
		if eqIdx > 0 && (schemeIdx < 0 || eqIdx < schemeIdx) {
			proto := strings.ToLower(strings.TrimSpace(entry[:eqIdx]))
			target := strings.TrimSpace(entry[eqIdx+1:])
			switch proto {
			case "http":
				cfg.httpURL = parseProxyEndpoint(target, "http")
			case "https":
				cfg.httpsURL = parseProxyEndpoint(target, "http")
			case "socks", "socks5":
				cfg.socksURL = parseProxyEndpoint(target, "socks5")
			}
			continue
		}
		if u := parseProxyEndpoint(entry, "http"); u != nil {
			if u.Scheme == "socks5" || u.Scheme == "socks5h" {
				cfg.socksURL = u
			} else {
				cfg.httpURL = u
				cfg.httpsURL = cloneURL(u)
			}
		}
	}

	for _, item := range strings.FieldsFunc(proxyOverride, func(r rune) bool {
		return r == ';' || r == ',' || unicode.IsSpace(r)
	}) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.EqualFold(item, "<local>") {
			cfg.excludeSimpleHostname = true
		}
		cfg.exceptions = append(cfg.exceptions, item)
	}
	return cfg
}

// parseLinuxGSettingsProxy parses `gsettings list-recursively org.gnome.system.proxy` output.
func parseLinuxGSettingsProxy(output string) systemProxyConfig {
	var (
		cfg          systemProxyConfig
		mode         string
		useSameProxy bool
		httpHost     string
		httpPort     int
		httpsHost    string
		httpsPort    int
		socksHost    string
		socksPort    int
	)

	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		schema, rest, ok := cutWhitespace(line)
		if !ok {
			continue
		}
		key, rawVal, ok := cutWhitespace(rest)
		if !ok {
			continue
		}
		switch schema {
		case "org.gnome.system.proxy":
			switch key {
			case "mode":
				mode = strings.ToLower(unquoteGVariantString(rawVal))
			case "use-same-proxy":
				useSameProxy = strings.EqualFold(strings.TrimSpace(rawVal), "true")
			case "ignore-hosts":
				cfg.exceptions = parseGVariantStringArray(rawVal)
			}
		case "org.gnome.system.proxy.http":
			switch key {
			case "host":
				httpHost = unquoteGVariantString(rawVal)
			case "port":
				httpPort = parseGVariantInt(rawVal)
			}
		case "org.gnome.system.proxy.https":
			switch key {
			case "host":
				httpsHost = unquoteGVariantString(rawVal)
			case "port":
				httpsPort = parseGVariantInt(rawVal)
			}
		case "org.gnome.system.proxy.socks":
			switch key {
			case "host":
				socksHost = unquoteGVariantString(rawVal)
			case "port":
				socksPort = parseGVariantInt(rawVal)
			}
		}
	}

	if mode != "manual" {
		return systemProxyConfig{}
	}

	cfg.httpURL = buildProxyHostPort(httpHost, httpPort, "http")
	cfg.httpsURL = buildProxyHostPort(httpsHost, httpsPort, "http")
	cfg.socksURL = buildProxyHostPort(socksHost, socksPort, "socks5")
	if useSameProxy && cfg.httpURL != nil && cfg.httpsURL == nil {
		cfg.httpsURL = cloneURL(cfg.httpURL)
	}
	return cfg
}

func cutWhitespace(s string) (head, tail string, ok bool) {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if unicode.IsSpace(r) {
			return s[:i], strings.TrimSpace(s[i:]), true
		}
	}
	return "", "", false
}

func unquoteGVariantString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func parseGVariantInt(raw string) int {
	s := strings.TrimSpace(raw)
	// Strip optional GVariant integer type annotation such as "uint32 8080" or "int32 8080".
	if _, tail, ok := cutWhitespace(s); ok {
		s = tail
	}
	v, _ := strconv.Atoi(s)
	return v
}

func parseGVariantStringArray(raw string) []string {
	s := strings.TrimSpace(raw)
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start < 0 || end <= start+1 {
		return nil
	}
	inner := strings.TrimSpace(s[start+1 : end])
	if inner == "" {
		return nil
	}
	var (
		out     []string
		current strings.Builder
		quote   byte
		escaped bool
	)
	flush := func() {
		item := strings.TrimSpace(current.String())
		current.Reset()
		if item != "" {
			out = append(out, item)
		}
	}
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escaped {
			current.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				current.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case ',':
			flush()
		default:
			if !unicode.IsSpace(rune(ch)) {
				current.WriteByte(ch)
			}
		}
	}
	flush()
	return out
}
