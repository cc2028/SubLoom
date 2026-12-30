package parser

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"backend/internal/model"
	"backend/internal/region"

	"gopkg.in/yaml.v3"
)

// ParsedNode is the normalized result before DB persistence.
type ParsedNode struct {
	Name       string
	Protocol   string
	Server     string
	Port       int
	AutoRegion string
	Config     model.CanonicalNodeConfig
}

// ComputeFingerprint returns a stable hash tying a node to its source + endpoint + core credential.
func ComputeFingerprint(subID *uint, protocol, server string, port int, cfg model.CanonicalNodeConfig) string {
	src := "manual"
	if subID != nil {
		src = fmt.Sprintf("sub:%d", *subID)
	}
	cred := credentialKey(protocol, cfg)
	raw := fmt.Sprintf("%s|%s|%s|%d|%s", src, strings.ToLower(protocol), strings.ToLower(strings.TrimSpace(server)), port, cred)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

// ComputeEndpointKey returns a source-independent deduplication key for export dedup.
func ComputeEndpointKey(protocol, server string, port int, cfg model.CanonicalNodeConfig) string {
	cred := credentialKey(protocol, cfg)
	raw := fmt.Sprintf("%s|%s|%d|%s", strings.ToLower(protocol), strings.ToLower(strings.TrimSpace(server)), port, cred)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

func credentialKey(protocol string, cfg model.CanonicalNodeConfig) string {
	switch NormalizeProtocol(protocol) {
	case "vless":
		return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s",
			cfg.UUID, cfg.Flow, cfg.Network, cfg.Path, cfg.Host, cfg.ServiceName, cfg.SNI, cfg.RealityPublicKey, cfg.RealityShortID)
	case "vmess":
		return fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s",
			cfg.UUID, cfg.AlterID, cfg.Network, cfg.Path, cfg.Host, cfg.ServiceName, cfg.SNI)
	case "trojan":
		return fmt.Sprintf("%s|%s|%s|%s|%s|%s",
			cfg.Password, cfg.Network, cfg.Path, cfg.Host, cfg.ServiceName, cfg.SNI)
	case "ss":
		return fmt.Sprintf("%s|%s|%s", cfg.Method, cfg.Password, cfg.Plugin)
	case "hysteria2":
		return fmt.Sprintf("%s|%s|%s|%s|%s", cfg.Password, cfg.Obfs, cfg.ObfsPassword, cfg.Ports, cfg.SNI)
	case "tuic":
		return fmt.Sprintf("%s|%s|%s", cfg.UUID, cfg.Password, cfg.SNI)
	case "socks5", "http":
		return fmt.Sprintf("%s|%s|%v", cfg.Username, cfg.Password, cfg.TLS)
	default:
		return cfg.UUID + "|" + cfg.Password
	}
}

// ParseUserinfo parses the Subscription-Userinfo response header.
func ParseUserinfo(header string) *model.SubscriptionUserinfo {
	if strings.TrimSpace(header) == "" {
		return nil
	}
	u := &model.SubscriptionUserinfo{}
	found := false
	for _, part := range strings.Split(header, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil {
			continue
		}
		found = true
		switch k {
		case "upload":
			u.Upload = v
		case "download":
			u.Download = v
		case "total":
			u.Total = v
		case "expire":
			u.Expire = v
		}
	}
	if !found {
		return nil
	}
	return u
}

var (
	infoExpireDateRe   = regexp.MustCompile(`(\d{4}[-/]\d{1,2}[-/]\d{1,2}(?:\s+\d{1,2}:\d{2}(?::\d{2})?)?)`)
	infoTrafficBytesRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(TB|TiB|GB|GiB|MB|MiB|KB|KiB|B|T|G|M|K)\b`)
)

// ExtractAndFilterInfoNodes extracts subscription expiry and remaining traffic from
// informational pseudo-nodes (e.g. VPN07 format) and filters those pseudo-nodes out.
func ExtractAndFilterInfoNodes(nodes []ParsedNode) ([]ParsedNode, *model.SubscriptionUserinfo) {
	filtered := make([]ParsedNode, 0, len(nodes))
	var info model.SubscriptionUserinfo
	hasInfo := false

	for _, n := range nodes {
		trimmed := strings.TrimSpace(n.Name)
		normalized := strings.ReplaceAll(trimmed, "：", ":")
		lower := strings.ToLower(normalized)

		isExpireNode := strings.HasPrefix(normalized, "套餐到期:") ||
			strings.HasPrefix(normalized, "到期时间:") ||
			strings.HasPrefix(normalized, "过期时间:") ||
			strings.HasPrefix(normalized, "到期:")
		isTrafficNode := strings.HasPrefix(normalized, "剩余流量:") ||
			strings.HasPrefix(normalized, "可用流量:") ||
			strings.HasPrefix(normalized, "流量剩余:")
		isOtherInfoNode := isAnnouncementInfoNode(normalized, lower)

		if isExpireNode {
			if ts := parseInfoDateToUnix(normalized); ts > 0 {
				info.Expire = ts
				hasInfo = true
			}
			continue
		}
		if isTrafficNode {
			if b := parseInfoTrafficBytes(normalized); b > 0 {
				info.Remaining = b
				hasInfo = true
			}
			continue
		}
		if isOtherInfoNode {
			continue
		}
		filtered = append(filtered, n)
	}

	if !hasInfo {
		return filtered, nil
	}
	return filtered, &info
}

func isAnnouncementInfoNode(normalized, lower string) bool {
	prefixes := []string{
		"客服邮箱:",
		"距离下次重置",
		"下次重置",
		"官网:",
		"备用官网:",
		"最新官网:",
		"官方网站:",
		"官方网址:",
		"永久导航",
		"最新导航",
		"导航地址",
		"永久地址",
		"最新地址",
		"备用地址",
		"防失联",
		"地址发布页",
		"免翻墙网址",
		"免翻墙地址",
		"免翻墙官网",
		"免翻墙导航",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(normalized, p) || strings.HasPrefix(lower, p) {
			return true
		}
	}

	compact := strings.ReplaceAll(lower, " ", "")
	containsPhrases := []string{
		"永久导航",
		"免翻墙网址",
		"免翻墙地址",
		"节点超时需要打开dns覆写",
		"打开dns覆写",
		"免费套餐均不保证速率和连接",
		"免费套餐均不保证",
		"不保证速率和连接",
		"地址发布页",
	}
	for _, phrase := range containsPhrases {
		if strings.Contains(lower, phrase) || strings.Contains(compact, phrase) {
			return true
		}
	}
	return false
}

func parseInfoDateToUnix(text string) int64 {
	m := infoExpireDateRe.FindString(text)
	if m == "" {
		return 0
	}
	m = strings.ReplaceAll(m, "/", "-")
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"2006-1-2 15:04:05",
		"2006-1-2 15:04",
		"2006-1-2",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, m, time.Local); err == nil {
			if !strings.Contains(m, ":") {
				t = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.Local)
			}
			return t.Unix()
		}
	}
	return 0
}

func parseInfoTrafficBytes(text string) int64 {
	m := infoTrafficBytesRe.FindStringSubmatch(text)
	if len(m) != 3 {
		return 0
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || val <= 0 {
		return 0
	}
	var mul float64 = 1
	switch strings.ToUpper(m[2]) {
	case "K", "KB", "KIB":
		mul = 1024
	case "M", "MB", "MIB":
		mul = 1024 * 1024
	case "G", "GB", "GIB":
		mul = 1024 * 1024 * 1024
	case "T", "TB", "TIB":
		mul = 1024 * 1024 * 1024 * 1024
	}
	return int64(val * mul)
}

// ParseAny auto-detects input format (Sing-box JSON, Clash/Mihomo YAML, Base64 or plain URI lines)
// and returns normalized ParsedNodes along with non-fatal warnings.
func ParseAny(raw string) ([]ParsedNode, []string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, fmt.Errorf("输入内容为空")
	}

	// 1. Sing-box JSON detection
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if nodes, warns, ok := tryParseSingboxJSON(trimmed); ok {
			return nodes, warns, nil
		}
	}

	// 2. Clash / Mihomo YAML detection
	if looksLikeClashYAML(trimmed) {
		if nodes, warns, err := parseClashYAML(raw); err == nil && len(nodes) > 0 {
			return nodes, warns, nil
		}
	}

	// 3. Plain URI lines (or try Base64 decode first if no scheme found)
	linesText := trimmed
	if !containsProxyScheme(trimmed) {
		if decoded, ok := tryDecodeBase64(trimmed); ok {
			if looksLikeClashYAML(decoded) {
				if nodes, warns, err := parseClashYAML(decoded); err == nil && len(nodes) > 0 {
					return nodes, warns, nil
				}
			}
			if strings.HasPrefix(strings.TrimSpace(decoded), "{") {
				if nodes, warns, ok2 := tryParseSingboxJSON(decoded); ok2 {
					return nodes, warns, nil
				}
			}
			linesText = decoded
		}
	}

	var nodes []ParsedNode
	var warnings []string
	for idx, line := range strings.Split(linesText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n, err := ParseURI(line)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("第 %d 行解析跳过: %v", idx+1, err))
			continue
		}
		nodes = append(nodes, n)
	}

	if len(nodes) == 0 {
		// Last-chance YAML attempt in case it was a bare YAML proxy list or single proxy map without "proxies:" header
		if yNodes, yWarns, err := parseClashYAML(raw); err == nil && len(yNodes) > 0 {
			return yNodes, yWarns, nil
		}
		if len(warnings) > 0 {
			return nil, warnings, fmt.Errorf("未解析到有效节点 (%s)", warnings[0])
		}
		return nil, nil, fmt.Errorf("未识别到支持的订阅或节点格式")
	}
	return nodes, warnings, nil
}

func containsProxyScheme(s string) bool {
	lower := strings.ToLower(s)
	for _, scheme := range []string{"vless://", "vmess://", "trojan://", "ss://", "hysteria2://", "hy2://", "tuic://", "socks5://", "socks://", "http://", "https://"} {
		if strings.Contains(lower, scheme) {
			return true
		}
	}
	return false
}

func looksLikeClashYAML(s string) bool {
	if strings.Contains(s, "proxies:") {
		return true
	}
	return strings.Contains(s, "server:") && (strings.Contains(s, "type:") || strings.Contains(s, "- name:") || strings.Contains(s, "- {"))
}

func dedentYAML(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := 0
		for indent < len(line) && (line[indent] == ' ' || line[indent] == '\t') {
			indent++
		}
		if minIndent == -1 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent <= 0 {
		return strings.Trim(normalized, "\n")
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			out = append(out, "")
			continue
		}
		if len(line) >= minIndent {
			out = append(out, line[minIndent:])
		} else {
			out = append(out, strings.TrimLeft(line, " \t"))
		}
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

func tryDecodeBase64(s string) (string, bool) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if len(cleaned) < 8 {
		return "", false
	}
	encodings := []*base64.Encoding{
		base64.RawStdEncoding,
		base64.StdEncoding,
		base64.RawURLEncoding,
		base64.URLEncoding,
	}
	for _, enc := range encodings {
		b, err := enc.DecodeString(cleaned)
		if err == nil && len(b) > 0 {
			out := string(b)
			if containsProxyScheme(out) || looksLikeClashYAML(out) || strings.HasPrefix(strings.TrimSpace(out), "{") {
				return out, true
			}
		}
	}
	return "", false
}

func decodeBase64Flexible(s string) ([]byte, error) {
	cleaned := strings.TrimSpace(s)
	cleaned = strings.TrimRight(cleaned, "=")
	if strings.ContainsAny(cleaned, "-_") {
		return base64.RawURLEncoding.DecodeString(cleaned)
	}
	return base64.RawStdEncoding.DecodeString(cleaned)
}

// ParseURI parses a single share link URI into a ParsedNode.
func ParseURI(uri string) (ParsedNode, error) {
	uri = strings.TrimSpace(uri)
	idx := strings.Index(uri, "://")
	if idx <= 0 {
		return ParsedNode{}, fmt.Errorf("缺少协议前缀")
	}
	scheme := strings.ToLower(uri[:idx])
	switch scheme {
	case "vless":
		return parseVLESS(uri)
	case "vmess":
		return parseVMess(uri)
	case "trojan":
		return parseTrojan(uri)
	case "ss":
		return parseSS(uri)
	case "hysteria2", "hy2":
		return parseHysteria2(uri)
	case "tuic":
		return parseTUIC(uri)
	case "socks", "socks5":
		return parseSocks(uri)
	case "http", "https":
		return parseHTTP(uri)
	default:
		return ParsedNode{}, fmt.Errorf("不支持的协议: %s", scheme)
	}
}

func finalizeNode(n ParsedNode) ParsedNode {
	if strings.TrimSpace(n.Name) == "" {
		n.Name = fmt.Sprintf("%s-%s:%d", strings.ToUpper(n.Protocol), n.Server, n.Port)
	}
	n.Name = strings.TrimSpace(n.Name)
	n.Server = strings.TrimSpace(n.Server)
	n.Protocol = normalizeProtocol(n.Protocol)
	if n.AutoRegion == "" {
		n.AutoRegion = region.Detect(n.Name, n.Server)
	}
	return n
}

// NormalizeProtocol canonicalizes protocol aliases into one of the 8 internal IR protocol names.
func NormalizeProtocol(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "shadowsocks", "ss":
		return "ss"
	case "hy2", "hysteria2":
		return "hysteria2"
	case "socks", "socks5":
		return "socks5"
	case "https", "http":
		return "http"
	default:
		return strings.ToLower(strings.TrimSpace(p))
	}
}

// IsSupportedProtocol reports whether a normalized protocol is one of the 8 supported IR protocols.
func IsSupportedProtocol(p string) bool {
	switch NormalizeProtocol(p) {
	case "vless", "vmess", "trojan", "ss", "hysteria2", "tuic", "socks5", "http":
		return true
	default:
		return false
	}
}

func normalizeProtocol(p string) string {
	return NormalizeProtocol(p)
}

func boolPtr(v bool) *bool { return &v }

func parseBoolParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func splitALPN(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parsePort(portStr string, def int) (int, error) {
	if portStr == "" {
		if def > 0 {
			return def, nil
		}
		return 0, fmt.Errorf("缺少端口")
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("无效端口: %s", portStr)
	}
	return p, nil
}

func unescapeName(s string) string {
	if u, err := url.QueryUnescape(s); err == nil {
		return u
	}
	return s
}

func stripScheme(uri string) string {
	if idx := strings.Index(uri, "://"); idx >= 0 {
		return uri[idx+3:]
	}
	return uri
}

func parseVLESS(uri string) (ParsedNode, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("vless 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 443)
	if err != nil {
		return ParsedNode{}, err
	}
	q := u.Query()
	security := strings.ToLower(q.Get("security"))
	netType := strings.ToLower(q.Get("type"))
	if netType == "" {
		netType = "tcp"
	}
	cfg := model.CanonicalNodeConfig{
		UUID:             u.User.Username(),
		Flow:             q.Get("flow"),
		Encryption:       q.Get("encryption"),
		Network:          netType,
		Path:             q.Get("path"),
		Host:             q.Get("host"),
		ServiceName:      q.Get("serviceName"),
		TLS:              security == "tls" || security == "reality",
		SNI:              firstNonEmpty(q.Get("sni"), q.Get("peer")),
		ALPN:             splitALPN(q.Get("alpn")),
		Fingerprint:      q.Get("fp"),
		SkipCertVerify:   parseBoolParam(firstNonEmpty(q.Get("allowInsecure"), q.Get("insecure"))),
		RealityPublicKey: q.Get("pbk"),
		RealityShortID:   q.Get("sid"),
		UDP:              boolPtr(true),
	}
	if cfg.UUID == "" {
		return ParsedNode{}, fmt.Errorf("vless 缺少 uuid")
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "vless",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseVMess(uri string) (ParsedNode, error) {
	body := stripScheme(uri)
	// Standard V2RayN base64 JSON
	if raw, err := decodeBase64Flexible(body); err == nil && strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		var m map[string]any
		if jerr := json.Unmarshal(raw, &m); jerr == nil {
			server := toString(m["add"])
			port := toInt(m["port"])
			uuid := toString(m["id"])
			if server == "" || port <= 0 || uuid == "" {
				return ParsedNode{}, fmt.Errorf("vmess JSON 缺少必填字段")
			}
			tlsVal := strings.ToLower(toString(m["tls"]))
			netType := strings.ToLower(toString(m["net"]))
			if netType == "" {
				netType = "tcp"
			}
			method := toString(m["scy"])
			if method == "" {
				method = "auto"
			}
			cfg := model.CanonicalNodeConfig{
				UUID:           uuid,
				AlterID:        toInt(m["aid"]),
				Method:         method,
				Network:        netType,
				Path:           toString(m["path"]),
				Host:           toString(m["host"]),
				TLS:            tlsVal == "tls" || tlsVal == "true" || tlsVal == "1",
				SNI:            firstNonEmpty(toString(m["sni"]), toString(m["host"])),
				ALPN:           splitALPN(toString(m["alpn"])),
				Fingerprint:    toString(m["fp"]),
				SkipCertVerify: parseBoolParam(toString(m["skip-cert-verify"])),
				UDP:            boolPtr(true),
			}
			if netType == "grpc" && cfg.ServiceName == "" {
				cfg.ServiceName = cfg.Path
			}
			return finalizeNode(ParsedNode{
				Name:     toString(m["ps"]),
				Protocol: "vmess",
				Server:   server,
				Port:     port,
				Config:   cfg,
			}), nil
		}
	}

	// Fallback: URI-style vmess://uuid@host:port?...#name
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, fmt.Errorf("vmess 解析失败: %w", err)
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("vmess 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 443)
	if err != nil {
		return ParsedNode{}, err
	}
	q := u.Query()
	cfg := model.CanonicalNodeConfig{
		UUID:           u.User.Username(),
		Method:         firstNonEmpty(q.Get("encryption"), q.Get("security"), "auto"),
		Network:        firstNonEmpty(q.Get("type"), "tcp"),
		Path:           q.Get("path"),
		Host:           q.Get("host"),
		ServiceName:    q.Get("serviceName"),
		TLS:            strings.EqualFold(q.Get("security"), "tls") || parseBoolParam(q.Get("tls")),
		SNI:            q.Get("sni"),
		SkipCertVerify: parseBoolParam(q.Get("allowInsecure")),
		UDP:            boolPtr(true),
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "vmess",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseTrojan(uri string) (ParsedNode, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("trojan 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 443)
	if err != nil {
		return ParsedNode{}, err
	}
	q := u.Query()
	pass := u.User.Username()
	if pass == "" {
		return ParsedNode{}, fmt.Errorf("trojan 缺少密码")
	}
	netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
	cfg := model.CanonicalNodeConfig{
		Password:       pass,
		Network:        netType,
		Path:           q.Get("path"),
		Host:           q.Get("host"),
		ServiceName:    q.Get("serviceName"),
		TLS:            true,
		SNI:            firstNonEmpty(q.Get("sni"), q.Get("peer")),
		ALPN:           splitALPN(q.Get("alpn")),
		Fingerprint:    q.Get("fp"),
		SkipCertVerify: parseBoolParam(firstNonEmpty(q.Get("allowInsecure"), q.Get("insecure"))),
		UDP:            boolPtr(true),
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "trojan",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseSS(uri string) (ParsedNode, error) {
	raw := stripScheme(uri)
	name := ""
	if hashIdx := strings.Index(raw, "#"); hashIdx >= 0 {
		name = unescapeName(raw[hashIdx+1:])
		raw = raw[:hashIdx]
	}

	var pluginStr string
	if qIdx := strings.Index(raw, "?"); qIdx >= 0 {
		if qv, err := url.ParseQuery(raw[qIdx+1:]); err == nil {
			pluginStr = qv.Get("plugin")
		}
		raw = raw[:qIdx]
	}

	var method, password, server string
	var port int

	if atIdx := strings.LastIndex(raw, "@"); atIdx >= 0 {
		// SIP002: userinfo@host:port
		userPart := raw[:atIdx]
		hostPort := raw[atIdx+1:]
		if decoded, err := decodeBase64Flexible(userPart); err == nil && strings.Contains(string(decoded), ":") {
			userPart = string(decoded)
		} else if unesc, err := url.QueryUnescape(userPart); err == nil {
			userPart = unesc
		}
		kv := strings.SplitN(userPart, ":", 2)
		if len(kv) != 2 {
			return ParsedNode{}, fmt.Errorf("ss 凭据格式无效")
		}
		method, password = kv[0], kv[1]
		u, err := url.Parse("ss://" + hostPort)
		if err != nil {
			return ParsedNode{}, err
		}
		server = u.Hostname()
		port, err = parsePort(u.Port(), 0)
		if err != nil {
			return ParsedNode{}, err
		}
	} else {
		// Legacy: base64(method:password@host:port)
		decoded, err := decodeBase64Flexible(raw)
		if err != nil {
			return ParsedNode{}, fmt.Errorf("ss base64 解码失败")
		}
		str := string(decoded)
		atIdx = strings.LastIndex(str, "@")
		if atIdx < 0 {
			return ParsedNode{}, fmt.Errorf("ss 格式无效")
		}
		kv := strings.SplitN(str[:atIdx], ":", 2)
		if len(kv) != 2 {
			return ParsedNode{}, fmt.Errorf("ss 凭据格式无效")
		}
		method, password = kv[0], kv[1]
		u, err := url.Parse("ss://" + str[atIdx+1:])
		if err != nil {
			return ParsedNode{}, err
		}
		server = u.Hostname()
		port, err = parsePort(u.Port(), 0)
		if err != nil {
			return ParsedNode{}, err
		}
	}

	if strings.TrimSpace(server) == "" {
		return ParsedNode{}, fmt.Errorf("ss 缺少服务器地址")
	}

	cfg := model.CanonicalNodeConfig{
		Method:   method,
		Password: password,
		UDP:      boolPtr(true),
	}
	if pluginStr != "" {
		parts := strings.Split(pluginStr, ";")
		cfg.Plugin = parts[0]
		if len(parts) > 1 {
			opts := map[string]any{}
			for _, p := range parts[1:] {
				kv := strings.SplitN(p, "=", 2)
				if len(kv) == 2 {
					opts[kv[0]] = kv[1]
				} else if kv[0] != "" {
					opts[kv[0]] = true
				}
			}
			cfg.PluginOpts = opts
		}
	}
	return finalizeNode(ParsedNode{
		Name:     name,
		Protocol: "ss",
		Server:   server,
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseHysteria2(uri string) (ParsedNode, error) {
	normalized := uri
	if strings.HasPrefix(strings.ToLower(normalized), "hy2://") {
		normalized = "hysteria2://" + normalized[6:]
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("hysteria2 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 443)
	if err != nil {
		return ParsedNode{}, err
	}
	q := u.Query()
	pass := u.User.Username()
	if p, ok := u.User.Password(); ok && p != "" {
		pass = pass + ":" + p
	}
	if pass == "" {
		return ParsedNode{}, fmt.Errorf("hysteria2 缺少密码")
	}
	cfg := model.CanonicalNodeConfig{
		Password:       pass,
		TLS:            true,
		SNI:            firstNonEmpty(q.Get("sni"), q.Get("peer")),
		ALPN:           splitALPN(q.Get("alpn")),
		SkipCertVerify: parseBoolParam(firstNonEmpty(q.Get("insecure"), q.Get("allowInsecure"))),
		Obfs:           q.Get("obfs"),
		ObfsPassword:   q.Get("obfs-password"),
		Ports:          q.Get("mport"),
		UpMbps:         parseMbps(q.Get("up")),
		DownMbps:       parseMbps(q.Get("down")),
		UDP:            boolPtr(true),
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "hysteria2",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseTUIC(uri string) (ParsedNode, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("tuic 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 443)
	if err != nil {
		return ParsedNode{}, err
	}
	q := u.Query()
	uuid := u.User.Username()
	pass, _ := u.User.Password()
	if uuid == "" {
		return ParsedNode{}, fmt.Errorf("tuic 缺少 uuid")
	}
	cfg := model.CanonicalNodeConfig{
		UUID:              uuid,
		Password:          pass,
		TLS:               true,
		SNI:               q.Get("sni"),
		ALPN:              splitALPN(q.Get("alpn")),
		SkipCertVerify:    parseBoolParam(firstNonEmpty(q.Get("allow_insecure"), q.Get("insecure"))),
		CongestionControl: firstNonEmpty(q.Get("congestion_control"), "bbr"),
		UDPRelayMode:      firstNonEmpty(q.Get("udp_relay_mode"), "native"),
		UDP:               boolPtr(true),
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "tuic",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseSocks(uri string) (ParsedNode, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("socks5 缺少服务器地址")
	}
	port, err := parsePort(u.Port(), 1080)
	if err != nil {
		return ParsedNode{}, err
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	// Some socks:// links base64-encode user:pass in username field
	if pass == "" && user != "" {
		if dec, derr := decodeBase64Flexible(user); derr == nil && strings.Contains(string(dec), ":") {
			parts := strings.SplitN(string(dec), ":", 2)
			user, pass = parts[0], parts[1]
		}
	}
	cfg := model.CanonicalNodeConfig{
		Username: user,
		Password: pass,
		UDP:      boolPtr(true),
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "socks5",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

func parseHTTP(uri string) (ParsedNode, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return ParsedNode{}, err
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return ParsedNode{}, fmt.Errorf("http 缺少服务器地址")
	}
	defPort := 80
	isTLS := strings.EqualFold(u.Scheme, "https")
	if isTLS {
		defPort = 443
	}
	port, err := parsePort(u.Port(), defPort)
	if err != nil {
		return ParsedNode{}, err
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	cfg := model.CanonicalNodeConfig{
		Username: user,
		Password: pass,
		TLS:      isTLS,
	}
	return finalizeNode(ParsedNode{
		Name:     unescapeName(u.Fragment),
		Protocol: "http",
		Server:   u.Hostname(),
		Port:     port,
		Config:   cfg,
	}), nil
}

// --- Clash / Mihomo YAML parser ---

type clashDoc struct {
	Proxies []map[string]any `yaml:"proxies"`
}

func parseClashYAML(raw string) ([]ParsedNode, []string, error) {
	cleaned := dedentYAML(raw)
	var doc clashDoc
	_ = yaml.Unmarshal([]byte(cleaned), &doc)

	proxies := doc.Proxies
	if len(proxies) == 0 && strings.HasPrefix(strings.TrimSpace(cleaned), "-") {
		var list []map[string]any
		if err := yaml.Unmarshal([]byte(cleaned), &list); err == nil && len(list) > 0 {
			proxies = list
		}
	}
	if len(proxies) == 0 {
		var single map[string]any
		if err := yaml.Unmarshal([]byte(cleaned), &single); err == nil && len(single) > 0 && single["server"] != nil && single["type"] != nil {
			proxies = []map[string]any{single}
		}
	}
	if len(proxies) == 0 {
		return nil, nil, fmt.Errorf("YAML 中未找到有效的 proxies 节点配置")
	}

	var nodes []ParsedNode
	var warnings []string
	for i, p := range proxies {
		n, err := parseClashProxyMap(p)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Clash 节点 #%d 跳过: %v", i+1, err))
			continue
		}
		nodes = append(nodes, n)
	}
	return nodes, warnings, nil
}

func parseClashProxyMap(m map[string]any) (ParsedNode, error) {
	proto := normalizeProtocol(toString(m["type"]))
	switch proto {
	case "vless", "vmess", "trojan", "ss", "hysteria2", "tuic", "socks5", "http":
	default:
		return ParsedNode{}, fmt.Errorf("不支持的 Clash 节点类型: %s", toString(m["type"]))
	}

	server := toString(m["server"])
	port := toInt(m["port"])
	if server == "" || port <= 0 {
		return ParsedNode{}, fmt.Errorf("缺少 server 或 port")
	}

	cfg := model.CanonicalNodeConfig{
		UUID:              toString(m["uuid"]),
		Password:          toString(m["password"]),
		Username:          toString(m["username"]),
		Method:            toString(m["cipher"]),
		AlterID:           toInt(m["alterId"]),
		Flow:              toString(m["flow"]),
		Network:           strings.ToLower(toString(m["network"])),
		TLS:               toBool(m["tls"]),
		SNI:               firstNonEmpty(toString(m["servername"]), toString(m["sni"])),
		ALPN:              toStringSlice(m["alpn"]),
		Fingerprint:       toString(m["client-fingerprint"]),
		SkipCertVerify:    toBool(m["skip-cert-verify"]),
		Obfs:              toString(m["obfs"]),
		ObfsPassword:      toString(m["obfs-password"]),
		Ports:             toString(m["ports"]),
		UpMbps:            parseMbps(toString(m["up"])),
		DownMbps:          parseMbps(toString(m["down"])),
		CongestionControl: toString(m["congestion-controller"]),
		UDPRelayMode:      toString(m["udp-relay-mode"]),
		Plugin:            toString(m["plugin"]),
	}

	if _, hasUDP := m["udp"]; hasUDP {
		cfg.UDP = boolPtr(toBool(m["udp"]))
	} else {
		cfg.UDP = boolPtr(true)
	}

	if proto == "trojan" || proto == "hysteria2" || proto == "tuic" {
		cfg.TLS = true
	}

	if ro, ok := toMap(m["reality-opts"]); ok {
		cfg.TLS = true
		cfg.RealityPublicKey = toString(ro["public-key"])
		cfg.RealityShortID = toString(ro["short-id"])
	}
	if ws, ok := toMap(m["ws-opts"]); ok {
		if toBool(ws["v2ray-http-upgrade"]) {
			cfg.Network = "httpupgrade"
		} else if cfg.Network == "" {
			cfg.Network = "ws"
		}
		cfg.Path = toString(ws["path"])
		if hdrs, ok2 := toMap(ws["headers"]); ok2 {
			cfg.Headers = map[string]string{}
			for k, v := range hdrs {
				cfg.Headers[k] = toString(v)
				if strings.EqualFold(k, "Host") {
					cfg.Host = toString(v)
				}
			}
		}
	}
	if grpc, ok := toMap(m["grpc-opts"]); ok {
		if cfg.Network == "" {
			cfg.Network = "grpc"
		}
		cfg.ServiceName = toString(grpc["grpc-service-name"])
	}
	if h2, ok := toMap(m["h2-opts"]); ok {
		if cfg.Network == "" {
			cfg.Network = "h2"
		}
		cfg.Path = toString(h2["path"])
		if hosts := toStringSlice(h2["host"]); len(hosts) > 0 {
			cfg.Host = hosts[0]
		}
	}
	if po, ok := toMap(m["plugin-opts"]); ok {
		cfg.PluginOpts = po
	}

	return finalizeNode(ParsedNode{
		Name:     toString(m["name"]),
		Protocol: proto,
		Server:   server,
		Port:     port,
		Config:   cfg,
	}), nil
}

// --- Sing-box JSON parser ---

func tryParseSingboxJSON(raw string) ([]ParsedNode, []string, bool) {
	var rawOutbounds []map[string]any
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rawOutbounds); err != nil || len(rawOutbounds) == 0 {
			return nil, nil, false
		}
	} else {
		var doc struct {
			Outbounds []map[string]any `json:"outbounds"`
		}
		if err := json.Unmarshal([]byte(trimmed), &doc); err != nil || len(doc.Outbounds) == 0 {
			return nil, nil, false
		}
		rawOutbounds = doc.Outbounds
	}

	var nodes []ParsedNode
	var warnings []string
	for i, ob := range rawOutbounds {
		t := normalizeProtocol(toString(ob["type"]))
		switch t {
		case "vless", "vmess", "trojan", "ss", "hysteria2", "tuic", "socks5", "http":
		case "direct", "block", "dns", "selector", "urltest":
			continue
		default:
			warnings = append(warnings, fmt.Sprintf("Sing-box outbound #%d 类型 %s 不支持，已跳过", i+1, toString(ob["type"])))
			continue
		}

		server := toString(ob["server"])
		port := toInt(ob["server_port"])
		if server == "" || port <= 0 {
			continue
		}
		cfg := model.CanonicalNodeConfig{
			UUID:              toString(ob["uuid"]),
			Password:          toString(ob["password"]),
			Username:          toString(ob["username"]),
			Method:            firstNonEmpty(toString(ob["method"]), toString(ob["security"])),
			AlterID:           toInt(ob["alter_id"]),
			Flow:              toString(ob["flow"]),
			UpMbps:            toInt(ob["up_mbps"]),
			DownMbps:          toInt(ob["down_mbps"]),
			CongestionControl: toString(ob["congestion_control"]),
			UDPRelayMode:      toString(ob["udp_relay_mode"]),
			Plugin:            toString(ob["plugin"]),
			UDP:               boolPtr(true),
		}
		if obfs, ok := toMap(ob["obfs"]); ok {
			cfg.Obfs = toString(obfs["type"])
			cfg.ObfsPassword = toString(obfs["password"])
		}
		if poStr := toString(ob["plugin_opts"]); poStr != "" {
			opts := map[string]any{}
			for _, part := range strings.Split(poStr, ";") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				kv := strings.SplitN(part, "=", 2)
				if len(kv) == 2 {
					opts[kv[0]] = kv[1]
				} else {
					opts[kv[0]] = true
				}
			}
			if len(opts) > 0 {
				cfg.PluginOpts = opts
			}
		}
		if sp := toStringSlice(ob["server_ports"]); len(sp) > 0 {
			converted := make([]string, 0, len(sp))
			for _, rng := range sp {
				converted = append(converted, strings.ReplaceAll(rng, ":", "-"))
			}
			cfg.Ports = strings.Join(converted, ",")
		}
		if tlsMap, ok := toMap(ob["tls"]); ok {
			cfg.TLS = toBool(tlsMap["enabled"])
			cfg.SNI = toString(tlsMap["server_name"])
			cfg.ALPN = toStringSlice(tlsMap["alpn"])
			cfg.SkipCertVerify = toBool(tlsMap["insecure"])
			if utls, ok2 := toMap(tlsMap["utls"]); ok2 && toBool(utls["enabled"]) {
				cfg.Fingerprint = toString(utls["fingerprint"])
			}
			if reality, ok2 := toMap(tlsMap["reality"]); ok2 && toBool(reality["enabled"]) {
				cfg.RealityPublicKey = toString(reality["public_key"])
				cfg.RealityShortID = toString(reality["short_id"])
			}
		}
		if tr, ok := toMap(ob["transport"]); ok {
			cfg.Network = strings.ToLower(toString(tr["type"]))
			cfg.Path = toString(tr["path"])
			cfg.ServiceName = toString(tr["service_name"])
			if h := toString(tr["host"]); h != "" {
				cfg.Host = h
			} else if hs := toStringSlice(tr["host"]); len(hs) > 0 {
				cfg.Host = hs[0]
			}
			if hdrs, ok2 := toMap(tr["headers"]); ok2 {
				cfg.Headers = map[string]string{}
				for k, v := range hdrs {
					cfg.Headers[k] = toString(v)
					if strings.EqualFold(k, "Host") && cfg.Host == "" {
						cfg.Host = toString(v)
					}
				}
			}
		}
		nodes = append(nodes, finalizeNode(ParsedNode{
			Name:     toString(ob["tag"]),
			Protocol: t,
			Server:   server,
			Port:     port,
			Config:   cfg,
		}))
	}

	if len(nodes) == 0 {
		return nil, warnings, false
	}
	return nodes, warnings, true
}

// --- helpers ---

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseMbps(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0
	}
	s = strings.TrimSuffix(s, "mbps")
	s = strings.TrimSuffix(s, "m")
	s = strings.TrimSpace(s)
	n, _ := strconv.Atoi(s)
	return n
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func toBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return parseBoolParam(x)
	case int:
		return x != 0
	case float64:
		return x != 0
	default:
		return false
	}
}

func toStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := toString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		return splitALPN(x)
	default:
		return nil
	}
}

func toMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	switch x := v.(type) {
	case map[string]any:
		return x, true
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprintf("%v", k)] = val
		}
		return out, true
	default:
		return nil, false
	}
}
