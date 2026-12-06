package gobridge

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ParsedNode represents a single imported VPN server or raw Xray JSON config.
type ParsedNode struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	RawURI   string `json:"raw_uri"`
	Summary  string `json:"summary"`
	PingMs   int    `json:"ping_ms"`
}

func makeNodeID(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:8])
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if mod := len(s) % 4; mod != 0 {
		s += strings.Repeat("=", 4-mod)
	}
	return base64.StdEncoding.DecodeString(s)
}

// ParseShareInput accepts a single share URI, multiple lines, Base64 subscription payload,
// or a raw Xray JSON config, and returns all valid nodes.
func ParseShareInput(raw string) ([]ParsedNode, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("пустая строка конфига или ссылки")
	}
	if strings.HasPrefix(trimmed, "{") {
		node, err := parseRawJSONNode(trimmed)
		if err != nil {
			return nil, err
		}
		return []ParsedNode{node}, nil
	}

	text := trimmed
	if !containsSchemePrefix(trimmed) {
		if dec, err := decodeBase64Flexible(trimmed); err == nil {
			cand := strings.TrimSpace(string(dec))
			if strings.HasPrefix(cand, "{") {
				node, jerr := parseRawJSONNode(cand)
				if jerr == nil {
					return []ParsedNode{node}, nil
				}
			}
			if containsSchemePrefix(cand) {
				text = cand
			}
		}
	}

	var nodes []ParsedNode
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		n, err := ParseNodeURI(line)
		if err != nil {
			continue
		}
		if !seen[n.ID] {
			seen[n.ID] = true
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("не найдено ни одной поддерживаемой ссылки (vless://, trojan://, ss://, vmess://, socks:// или JSON)")
	}
	return nodes, nil
}

func containsSchemePrefix(s string) bool {
	lower := strings.ToLower(s)
	for _, p := range []string{"vless://", "trojan://", "ss://", "vmess://", "socks://", "socks5://"} {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// ParseNodeURI validates a single share URI or JSON config into ParsedNode metadata.
func ParseNodeURI(raw string) (ParsedNode, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		return parseRawJSONNode(raw)
	}
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESSMeta(raw)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojanMeta(raw)
	case strings.HasPrefix(lower, "ss://"):
		return parseSSMeta(raw)
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMessMeta(raw)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"):
		return parseSocksMeta(raw)
	default:
		return ParsedNode{}, fmt.Errorf("неподдерживаемый формат ссылки")
	}
}

func parseRawJSONNode(raw string) (ParsedNode, error) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return ParsedNode{}, fmt.Errorf("некорректный JSON конфиг: %w", err)
	}
	outbounds, _ := doc["outbounds"].([]any)
	if len(outbounds) == 0 {
		return ParsedNode{}, errors.New("в JSON конфиге отсутствует секция outbounds")
	}
	proto := "json"
	host := ""
	port := 0
	if first, ok := outbounds[0].(map[string]any); ok {
		if p, ok := first["protocol"].(string); ok && p != "" {
			proto = p
		}
		if settings, ok := first["settings"].(map[string]any); ok {
			if vnext, ok := settings["vnext"].([]any); ok && len(vnext) > 0 {
				if srv, ok := vnext[0].(map[string]any); ok {
					host, _ = srv["address"].(string)
					if pf, ok := srv["port"].(float64); ok {
						port = int(pf)
					}
				}
			} else if srvs, ok := settings["servers"].([]any); ok && len(srvs) > 0 {
				if srv, ok := srvs[0].(map[string]any); ok {
					host, _ = srv["address"].(string)
					if pf, ok := srv["port"].(float64); ok {
						port = int(pf)
					}
				}
			}
		}
	}
	name := "Xray JSON"
	if host != "" {
		name = fmt.Sprintf("Xray (%s)", host)
	}
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     name,
		Protocol: "JSON · " + strings.ToUpper(proto),
		Host:     host,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", host, port),
	}, nil
}

func parseURLClean(raw string) (*url.URL, string, int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", 0, err
	}
	host := u.Hostname()
	portStr := u.Port()
	if host == "" || portStr == "" {
		return nil, "", 0, errors.New("не указан адрес или порт сервера")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return nil, "", 0, fmt.Errorf("некорректный порт: %q", portStr)
	}
	return u, host, port, nil
}

func cleanRemark(frag, fallbackHost string) string {
	s, err := url.QueryUnescape(frag)
	if err != nil {
		s = frag
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return fallbackHost
	}
	return s
}

func parseVLESSMeta(raw string) (ParsedNode, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return ParsedNode{}, err
	}
	if u.User == nil || u.User.Username() == "" {
		return ParsedNode{}, errors.New("в vless:// отсутствует UUID")
	}
	q := u.Query()
	netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
	sec := strings.ToLower(firstNonEmpty(q.Get("security"), "none"))
	label := "VLESS"
	if sec == "reality" {
		label = "VLESS Reality"
	} else if sec == "tls" {
		label = "VLESS TLS"
	}
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     cleanRemark(u.Fragment, host),
		Protocol: label + " · " + strings.ToUpper(netType),
		Host:     host,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", host, port),
	}, nil
}

func parseTrojanMeta(raw string) (ParsedNode, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return ParsedNode{}, err
	}
	if u.User == nil || u.User.Username() == "" {
		return ParsedNode{}, errors.New("в trojan:// отсутствует пароль")
	}
	q := u.Query()
	netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
	sec := strings.ToLower(firstNonEmpty(q.Get("security"), "tls"))
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     cleanRemark(u.Fragment, host),
		Protocol: "Trojan " + strings.ToUpper(sec) + " · " + strings.ToUpper(netType),
		Host:     host,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", host, port),
	}, nil
}

func parseSSComponents(raw string) (method, password, host string, port int, name string, err error) {
	body := strings.TrimSpace(raw)
	body = body[len("ss://"):]
	frag := ""
	if idx := strings.IndexByte(body, '#'); idx >= 0 {
		frag = body[idx+1:]
		body = body[:idx]
	}
	if qIdx := strings.IndexByte(body, '?'); qIdx >= 0 {
		body = body[:qIdx]
	}

	if at := strings.LastIndexByte(body, '@'); at >= 0 {
		userPart := body[:at]
		hostPort := body[at+1:]
		if !strings.Contains(userPart, ":") {
			if dec, derr := decodeBase64Flexible(userPart); derr == nil {
				userPart = string(dec)
			}
		}
		colon := strings.IndexByte(userPart, ':')
		if colon <= 0 {
			return "", "", "", 0, "", errors.New("некорректные учетные данные ss://")
		}
		method = userPart[:colon]
		password = userPart[colon+1:]
		u, h, p, perr := parseURLClean("ss://x@" + hostPort)
		if perr != nil {
			return "", "", "", 0, "", perr
		}
		_ = u
		host, port = h, p
	} else {
		dec, derr := decodeBase64Flexible(body)
		if derr != nil {
			return "", "", "", 0, "", errors.New("не удалось декодировать ss://")
		}
		u, h, p, perr := parseURLClean("ss://" + string(dec))
		if perr != nil || u.User == nil {
			return "", "", "", 0, "", errors.New("некорректная legacy ссылка ss://")
		}
		method = u.User.Username()
		password, _ = u.User.Password()
		host, port = h, p
	}
	name = cleanRemark(frag, host)
	return method, password, host, port, name, nil
}

func parseSSMeta(raw string) (ParsedNode, error) {
	method, _, host, port, name, err := parseSSComponents(raw)
	if err != nil {
		return ParsedNode{}, err
	}
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     name,
		Protocol: "SS · " + method,
		Host:     host,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", host, port),
	}, nil
}

type vmessPayload struct {
	V    any    `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	FP   string `json:"fp"`
	ALPN string `json:"alpn"`
}

func anyToInt(v any, def int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return def
}

func parseVMessPayload(raw string) (vmessPayload, int, error) {
	body := strings.TrimSpace(raw)[len("vmess://"):]
	dec, err := decodeBase64Flexible(body)
	if err != nil {
		return vmessPayload{}, 0, fmt.Errorf("некорректная base64 ссылка vmess://: %w", err)
	}
	var p vmessPayload
	if err := json.Unmarshal(dec, &p); err != nil {
		return vmessPayload{}, 0, fmt.Errorf("некорректный JSON внутри vmess://: %w", err)
	}
	port := anyToInt(p.Port, 0)
	if p.Add == "" || port <= 0 || p.ID == "" {
		return vmessPayload{}, 0, errors.New("в vmess:// отсутствуют add/port/id")
	}
	return p, port, nil
}

func parseVMessMeta(raw string) (ParsedNode, error) {
	p, port, err := parseVMessPayload(raw)
	if err != nil {
		return ParsedNode{}, err
	}
	name := strings.TrimSpace(p.PS)
	if name == "" {
		name = p.Add
	}
	netType := strings.ToLower(firstNonEmpty(p.Net, "tcp"))
	sec := ""
	if strings.EqualFold(p.TLS, "tls") {
		sec = " TLS"
	}
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     name,
		Protocol: "VMess" + sec + " · " + strings.ToUpper(netType),
		Host:     p.Add,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", p.Add, port),
	}, nil
}

func parseSocksMeta(raw string) (ParsedNode, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return ParsedNode{}, err
	}
	return ParsedNode{
		ID:       makeNodeID(raw),
		Name:     cleanRemark(u.Fragment, host),
		Protocol: "SOCKS5",
		Host:     host,
		Port:     port,
		RawURI:   raw,
		Summary:  fmt.Sprintf("%s:%d", host, port),
	}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// BuildXrayConfigJSON converts a share URI or raw Xray JSON config into a complete Xray JSON
// config listening locally on listenAddr (e.g. 127.0.0.1:41234) with mux disabled for Multi-WAN.
func BuildXrayConfigJSON(rawInput string, listenHost string, listenPort int) ([]byte, error) {
	raw := strings.TrimSpace(rawInput)
	inbound := map[string]any{
		"tag":      "socks-in",
		"listen":   listenHost,
		"port":     listenPort,
		"protocol": "socks",
		"settings": map[string]any{
			"auth": "noauth",
			"udp":  true,
		},
		"sniffing": map[string]any{
			"enabled":      false,
			"destOverride": []string{},
		},
	}

	if strings.HasPrefix(raw, "{") {
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, fmt.Errorf("JSON parse error: %w", err)
		}
		if outs, ok := doc["outbounds"].([]any); ok {
			for _, item := range outs {
				if om, ok := item.(map[string]any); ok {
					// Disable mux so individual flows spread across Wi-Fi + 4G.
					delete(om, "mux")
				}
			}
		}
		doc["inbounds"] = []any{inbound}
		return json.Marshal(doc)
	}

	var ob map[string]any
	var err error
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "vless://"):
		ob, err = buildVLESSOutbound(raw)
	case strings.HasPrefix(lower, "trojan://"):
		ob, err = buildTrojanOutbound(raw)
	case strings.HasPrefix(lower, "ss://"):
		ob, err = buildSSOutbound(raw)
	case strings.HasPrefix(lower, "vmess://"):
		ob, err = buildVMessOutbound(raw)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"):
		ob, err = buildSocksOutbound(raw)
	default:
		err = errors.New("неподдерживаемый протокол")
	}
	if err != nil {
		return nil, err
	}

	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "warning",
		},
		"inbounds": []any{inbound},
		"outbounds": []any{
			ob,
			map[string]any{"tag": "direct", "protocol": "freedom"},
		},
	}
	return json.Marshal(cfg)
}

func buildStreamSettings(q url.Values, defaultHost string) map[string]any {
	netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
	if netType == "raw" {
		netType = "tcp"
	}
	if netType == "splithttp" {
		netType = "xhttp"
	}
	sec := strings.ToLower(firstNonEmpty(q.Get("security"), "none"))
	ss := map[string]any{
		"network":  netType,
		"security": sec,
	}
	sni := firstNonEmpty(q.Get("sni"), q.Get("host"), defaultHost)
	fp := firstNonEmpty(q.Get("fp"), "chrome")

	switch sec {
	case "tls":
		tlsCfg := map[string]any{
			"serverName":  sni,
			"fingerprint": fp,
		}
		if alpn := strings.TrimSpace(q.Get("alpn")); alpn != "" {
			tlsCfg["alpn"] = strings.Split(alpn, ",")
		}
		if q.Get("allowInsecure") == "1" || strings.EqualFold(q.Get("allowInsecure"), "true") {
			tlsCfg["allowInsecure"] = true
		}
		ss["tlsSettings"] = tlsCfg
	case "reality":
		ss["realitySettings"] = map[string]any{
			"show":        false,
			"fingerprint": fp,
			"serverName":  sni,
			"publicKey":   strings.TrimSpace(q.Get("pbk")),
			"shortId":     strings.TrimSpace(q.Get("sid")),
			"spiderX":     strings.TrimSpace(q.Get("spx")),
		}
	}

	wsHost := strings.TrimSpace(q.Get("host"))
	path := firstNonEmpty(q.Get("path"), "/")

	switch netType {
	case "ws":
		wsCfg := map[string]any{"path": path}
		if wsHost != "" {
			wsCfg["host"] = wsHost
			wsCfg["headers"] = map[string]string{"Host": wsHost}
		}
		ss["wsSettings"] = wsCfg
	case "httpupgrade":
		huCfg := map[string]any{"path": path}
		if wsHost != "" {
			huCfg["host"] = wsHost
		}
		ss["httpupgradeSettings"] = huCfg
	case "xhttp":
		xCfg := map[string]any{"path": path}
		if wsHost != "" {
			xCfg["host"] = wsHost
		}
		if m := strings.TrimSpace(q.Get("mode")); m != "" {
			xCfg["mode"] = m
		}
		ss["xhttpSettings"] = xCfg
	case "grpc":
		ss["grpcSettings"] = map[string]any{
			"serviceName": firstNonEmpty(q.Get("serviceName"), q.Get("path")),
			"multiMode":   q.Get("mode") == "multi",
		}
	case "tcp":
		if strings.EqualFold(q.Get("headerType"), "http") {
			hosts := []string{}
			if wsHost != "" {
				hosts = strings.Split(wsHost, ",")
			}
			ss["tcpSettings"] = map[string]any{
				"header": map[string]any{
					"type": "http",
					"request": map[string]any{
						"path":    strings.Split(path, ","),
						"headers": map[string]any{"Host": hosts},
					},
				},
			}
		}
	}
	return ss
}

func buildVLESSOutbound(raw string) (map[string]any, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	user := map[string]any{
		"id":         u.User.Username(),
		"encryption": firstNonEmpty(q.Get("encryption"), "none"),
	}
	if flow := strings.TrimSpace(q.Get("flow")); flow != "" {
		user["flow"] = flow
	}
	return map[string]any{
		"tag":      "proxy",
		"protocol": "vless",
		"settings": map[string]any{
			"vnext": []any{
				map[string]any{
					"address": host,
					"port":    port,
					"users":   []any{user},
				},
			},
		},
		"streamSettings": buildStreamSettings(q, host),
		"mux":            map[string]any{"enabled": false},
	}, nil
}

func buildTrojanOutbound(raw string) (map[string]any, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if q.Get("security") == "" {
		q.Set("security", "tls")
	}
	return map[string]any{
		"tag":      "proxy",
		"protocol": "trojan",
		"settings": map[string]any{
			"servers": []any{
				map[string]any{
					"address":  host,
					"port":     port,
					"password": u.User.Username(),
				},
			},
		},
		"streamSettings": buildStreamSettings(q, host),
		"mux":            map[string]any{"enabled": false},
	}, nil
}

func buildSSOutbound(raw string) (map[string]any, error) {
	method, password, host, port, _, err := parseSSComponents(raw)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"tag":      "proxy",
		"protocol": "shadowsocks",
		"settings": map[string]any{
			"servers": []any{
				map[string]any{
					"address":  host,
					"port":     port,
					"method":   method,
					"password": password,
				},
			},
		},
		"mux": map[string]any{"enabled": false},
	}, nil
}

func buildVMessOutbound(raw string) (map[string]any, error) {
	p, port, err := parseVMessPayload(raw)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("type", firstNonEmpty(p.Net, "tcp"))
	if strings.EqualFold(p.TLS, "tls") {
		q.Set("security", "tls")
	} else {
		q.Set("security", "none")
	}
	if p.SNI != "" {
		q.Set("sni", p.SNI)
	}
	if p.Host != "" {
		q.Set("host", p.Host)
	}
	if p.Path != "" {
		q.Set("path", p.Path)
	}
	if p.FP != "" {
		q.Set("fp", p.FP)
	}
	if p.ALPN != "" {
		q.Set("alpn", p.ALPN)
	}
	if p.Type == "http" {
		q.Set("headerType", "http")
	}
	return map[string]any{
		"tag":      "proxy",
		"protocol": "vmess",
		"settings": map[string]any{
			"vnext": []any{
				map[string]any{
					"address": p.Add,
					"port":    port,
					"users": []any{
						map[string]any{
							"id":       p.ID,
							"alterId":  anyToInt(p.Aid, 0),
							"security": firstNonEmpty(p.Scy, "auto"),
						},
					},
				},
			},
		},
		"streamSettings": buildStreamSettings(q, p.Add),
		"mux":            map[string]any{"enabled": false},
	}, nil
}

func buildSocksOutbound(raw string) (map[string]any, error) {
	u, host, port, err := parseURLClean(raw)
	if err != nil {
		return nil, err
	}
	srv := map[string]any{
		"address": host,
		"port":    port,
	}
	if u.User != nil && u.User.Username() != "" {
		pass, _ := u.User.Password()
		srv["users"] = []any{
			map[string]any{
				"user": u.User.Username(),
				"pass": pass,
			},
		}
	}
	return map[string]any{
		"tag":      "proxy",
		"protocol": "socks",
		"settings": map[string]any{
			"servers": []any{srv},
		},
	}, nil
}
