// Package config 负责配置格式转换（YAML/JSON/INI/TOML 互转）与校验。
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/ini.v1"
	"gopkg.in/yaml.v3"
)

// Format 是配置格式。
type Format string

const (
	FormatTOML Format = "toml"
	FormatYAML Format = "yaml"
	FormatJSON Format = "json"
	FormatINI  Format = "ini"
)

// Error 是带格式/行号信息的转换错误。
type Error struct {
	Format Format
	Line   int
	Msg    string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s 第 %d 行: %s", e.Format, e.Line, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.Format, e.Msg)
}

// DetectFormat 根据文件名/内容猜测格式。
func DetectFormat(name, content string) Format {
	low := strings.ToLower(name)
	switch {
	case strings.HasSuffix(low, ".yaml"), strings.HasSuffix(low, ".yml"):
		return FormatYAML
	case strings.HasSuffix(low, ".json"):
		return FormatJSON
	case strings.HasSuffix(low, ".ini"):
		return FormatINI
	case strings.HasSuffix(low, ".toml"):
		return FormatTOML
	}
	trim := strings.TrimSpace(content)
	if strings.HasPrefix(trim, "{") {
		return FormatJSON
	}
	if strings.HasPrefix(trim, "[") && strings.Contains(trim, "=") {
		return FormatINI
	}
	if strings.Contains(trim, "=") && !strings.Contains(trim, ":") {
		return FormatTOML
	}
	return FormatYAML
}

// ValidateTOML 校验 TOML 语法。
func ValidateTOML(src string) error {
	_, err := parseTOML(src)
	return err
}

// Convert 将任意支持格式转换为 TOML 文本。输入为 TOML 时直接校验并原样返回。
func Convert(src string, format Format) (string, error) {
	if format == FormatTOML {
		if err := ValidateTOML(src); err != nil {
			return "", err
		}
		return normalizeNewline(src), nil
	}
	v, err := parseConfig(src, format)
	if err != nil {
		return "", err
	}
	return encodeTOML(v)
}

// ConvertTo 将配置从 from 格式转换为 to 格式（支持 TOML/YAML/JSON/INI 互相转换）。
func ConvertTo(src string, from, to Format) (string, error) {
	if to == "" {
		to = FormatTOML
	}
	switch to {
	case FormatTOML, FormatYAML, FormatJSON, FormatINI:
	default:
		return "", &Error{Format: to, Msg: "不支持的目标格式"}
	}
	if from == to && from == FormatTOML {
		if err := ValidateTOML(src); err != nil {
			return "", err
		}
		return normalizeNewline(src), nil
	}
	v, err := parseConfig(src, from)
	if err != nil {
		return "", err
	}
	switch to {
	case FormatTOML:
		return encodeTOML(v)
	case FormatYAML:
		return encodeYAML(v)
	case FormatJSON:
		return encodeJSON(v)
	default:
		return encodeINI(v)
	}
}

func parseConfig(src string, format Format) (map[string]any, error) {
	switch format {
	case FormatTOML:
		return parseTOML(src)
	case FormatYAML:
		return parseYAML(src)
	case FormatJSON:
		return parseJSON(src)
	case FormatINI:
		return parseINI(src)
	default:
		return nil, &Error{Format: format, Msg: "不支持的配置格式"}
	}
}

// spaceSections 合并连续空行、去除首尾空行，并在每个表头/段头前插入一个空行，
// 让 TOML / INI 的分段结构更清晰（如 [[proxies]]、[webServer] 前）。
func spaceSections(s string) string {
	s = normalizeNewline(s)
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	out := make([]string, 0, len(lines)+8)
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "[") && len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n") + "\n"
}

func normalizeNewline(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func lineOfOffset(src string, offset int) int {
	if offset < 0 {
		offset = 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	return 1 + strings.Count(src[:offset], "\n")
}

// ---- TOML ----

func parseTOML(src string) (map[string]any, error) {
	var v map[string]any
	if err := toml.Unmarshal([]byte(src), &v); err != nil {
		line := 0
		if derr, ok := err.(*toml.DecodeError); ok {
			row, _ := derr.Position()
			line = row
		}
		return nil, &Error{Format: FormatTOML, Line: line, Msg: err.Error()}
	}
	if v == nil {
		v = map[string]any{}
	}
	return v, nil
}

// ---- YAML ----

func parseYAML(src string) (map[string]any, error) {
	var m map[string]any
	if err := yaml.Unmarshal([]byte(src), &m); err != nil {
		return nil, &Error{Format: FormatYAML, Line: yamlErrorLine(err.Error()), Msg: cleanYAMLError(err.Error())}
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func yamlErrorLine(msg string) int {
	i := strings.Index(msg, "line ")
	if i < 0 {
		return 0
	}
	rest := msg[i+5:]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.Atoi(rest[:end])
	return n
}

func cleanYAMLError(msg string) string {
	msg = strings.TrimPrefix(msg, "yaml: ")
	return strings.TrimSpace(msg)
}

// ---- JSON ----

func parseJSON(src string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(src))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		line := 0
		if se, ok := err.(*json.SyntaxError); ok {
			line = lineOfOffset(src, int(se.Offset))
		} else if err.Error() == "EOF" || strings.Contains(err.Error(), "unexpected EOF") {
			line = strings.Count(src, "\n") + 1
		}
		return nil, &Error{Format: FormatJSON, Line: line, Msg: err.Error()}
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, &Error{Format: FormatJSON, Line: 1, Msg: "顶层必须是对象"}
	}
	conv, err := normalizeJSONValue(m)
	if err != nil {
		return nil, err
	}
	return conv.(map[string]any), nil
}

func normalizeJSONValue(v any) (any, error) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		f, err := x.Float64()
		if err != nil {
			return nil, fmt.Errorf("无效数字 %q", x.String())
		}
		return f, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			cv, err := normalizeJSONValue(val)
			if err != nil {
				return nil, err
			}
			out[k] = cv
		}
		return out, nil
	case []any:
		out := make([]any, 0, len(x))
		for _, val := range x {
			cv, err := normalizeJSONValue(val)
			if err != nil {
				return nil, err
			}
			out = append(out, cv)
		}
		return out, nil
	}
	return v, nil
}

// ---- INI (gopkg.in/ini.v1；兼容 frpc 旧版 [common] + [proxy] 配置) ----

// legacy common 键（旧版 INI） -> 新版 TOML 路径。
var legacyCommonKeys = map[string]string{
	"server_addr":                       "serverAddr",
	"server_port":                       "serverPort",
	"user":                              "user",
	"authentication_method":             "auth.method",
	"auth_method":                       "auth.method",
	"token":                             "auth.token",
	"admin_addr":                        "webServer.addr",
	"admin_port":                        "webServer.port",
	"admin_user":                        "webServer.user",
	"admin_pwd":                         "webServer.password",
	"protocol":                          "transport.protocol",
	"dns_server":                        "dnsServer",
	"heartbeat_interval":                "transport.heartbeatInterval",
	"heartbeat_timeout":                 "transport.heartbeatTimeout",
	"connect_server_timeout":            "transport.dialServerTimeout",
	"login_fail_exit":                   "loginFailExit",
	"udp_packet_size":                   "udpPacketSize",
	"pool_count":                        "transport.poolCount",
	"tcp_mux":                           "transport.tcpMux",
	"tcp_mux_keepalive_interval":        "transport.tcpMuxKeepaliveInterval",
	"tcp_mux_max_streams":               "transport.tcpMuxMaxStreams",
	"tls_enable":                        "transport.tls.enable",
	"tls_server_name":                   "transport.tls.serverName",
	"tls_trusted_ca_file":               "transport.tls.trustedCaFile",
	"tls_cert_file":                     "transport.tls.certFile",
	"tls_key_file":                      "transport.tls.keyFile",
	"disable_custom_tls_first_byte":     "transport.tls.disableCustomTlsFirstByte",
	"tls_disable_custom_tls_first_byte": "transport.tls.disableCustomTlsFirstByte",
	"log_file":                          "log.file",
	"log_level":                         "log.level",
	"log_max_days":                      "log.maxDays",
	"log_to":                            "log.to",
	"disable_log_color":                 "log.disablePrintColor",
	"http_proxy":                        "transport.httpProxy",
	"https_proxy":                       "transport.httpsProxy",
}

// legacy proxy 键（旧版 INI） -> 新版 TOML 路径。
var legacyProxyKeys = map[string]string{
	"local_ip":               "localIP",
	"local_port":             "localPort",
	"remote_port":            "remotePort",
	"custom_domains":         "customDomains",
	"subdomain":              "subdomain",
	"locations":              "locations",
	"host_header_rewrite":    "hostHeaderRewrite",
	"http_user":              "httpUser",
	"http_password":          "httpPassword",
	"sk":                     "secretKey",
	"allow_users":            "allowUsers",
	"use_encryption":         "transport.useEncryption",
	"use_compression":        "transport.useCompression",
	"bandwidth_limit":        "transport.bandwidthLimit",
	"bandwidth_limit_mode":   "transport.bandwidthLimitMode",
	"proxy_protocol_version": "transport.proxyProtocolVersion",
	"group":                  "loadBalancer.group",
	"group_key":              "loadBalancer.groupKey",
	"plugin":                 "plugin.type",
}

var legacyListKeys = map[string]bool{
	"custom_domains":        true,
	"locations":             true,
	"allow_users":           true,
	"plugin_custom_domains": true,
}

func parseINI(src string) (map[string]any, error) {
	f, err := ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: false}, []byte(src))
	if err != nil {
		return nil, &Error{Format: FormatINI, Line: iniErrorLine(err.Error()), Msg: cleanINIError(err.Error())}
	}
	out := map[string]any{}
	hasCommon := f.HasSection("common") && f.Section("common").HasKey("server_addr")
	if !hasCommon && len(f.Sections()) <= 1 {
		// 普通 INI：段落映射为 TOML 表，DEFAULT 段映射为顶层键。
		for _, sec := range f.Sections() {
			if sec.Name() == ini.DefaultSection || sec.Name() == "" {
				for _, k := range sec.Keys() {
					out[k.Name()] = iniValue(k.Value())
				}
				continue
			}
			sub := ensureSub(out, sec.Name())
			for _, k := range sec.Keys() {
				sub[k.Name()] = iniValue(k.Value())
			}
		}
		return out, nil
	}

	common := f.Section("common")
	for _, k := range common.Keys() {
		name := k.Name()
		if path, ok := legacyCommonKeys[name]; ok {
			setPath(out, path, iniValue(k.Value()))
		} else if name != "common" {
			out[toCamel(name)] = iniValue(k.Value())
		}
	}

	proxies := []any{}
	for _, sec := range f.Sections() {
		if sec.Name() == ini.DefaultSection || sec.Name() == "common" {
			continue
		}
		p, ok := legacyProxy(sec)
		if !ok {
			continue
		}
		proxies = append(proxies, p)
	}
	if len(proxies) > 0 {
		out["proxies"] = proxies
	}
	return out, nil
}

func legacyProxy(sec *ini.Section) (map[string]any, bool) {
	typ := sec.Key("type").String()
	if typ == "" {
		return nil, false
	}
	p := map[string]any{
		"name": sec.Name(),
		"type": typ,
	}
	for _, k := range sec.Keys() {
		name := k.Name()
		val := k.Value()
		switch {
		case name == "type":
			continue
		case name == "plugin":
			setSub(p, "plugin", "type", val)
		case strings.HasPrefix(name, "plugin_"):
			sub := strings.TrimPrefix(name, "plugin_")
			if legacyListKeys[name] {
				setSub(p, "plugin", toCamel(sub), splitList(val))
			} else {
				setSub(p, "plugin", toCamel(sub), iniValue(val))
			}
		case strings.HasPrefix(name, "health_check_"):
			sub := strings.TrimPrefix(name, "health_check_")
			setSub(p, "healthCheck", toCamel(sub), iniValue(val))
		default:
			if path, ok := legacyProxyKeys[name]; ok {
				if legacyListKeys[name] {
					setPath(p, path, splitList(val))
				} else {
					setPath(p, path, iniValue(val))
				}
			} else {
				p[toCamel(name)] = iniValue(val)
			}
		}
	}
	return p, true
}

func ensureMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

// setSub 写入两级表 o[a][b] = val。
func setSub(o map[string]any, a, b string, val any) {
	ensureSub(o, a)[b] = val
}

// ensureSub 返回 o[a] 子表。
func ensureSub(o map[string]any, a string) map[string]any {
	m, ok := o[a].(map[string]any)
	if !ok {
		m = map[string]any{}
		o[a] = m
	}
	return m
}

// setPath 按点分路径写入嵌套 map。
func setPath(o map[string]any, path string, val any) {
	parts := strings.Split(path, ".")
	cur := o
	for i, part := range parts {
		if i == len(parts)-1 {
			cur[part] = val
			return
		}
		cur = ensureSub(cur, part)
	}
}

func splitList(s string) []any {
	parts := strings.Split(s, ",")
	out := []any{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func iniValue(v string) any {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if strings.EqualFold(v, "true") {
		return true
	}
	if strings.EqualFold(v, "false") {
		return false
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && strings.Contains(v, ".") {
		return f
	}
	return v
}

func iniErrorLine(msg string) int {
	i := strings.Index(msg, "line ")
	if i < 0 {
		return 0
	}
	rest := msg[i+5:]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, _ := strconv.Atoi(rest[:end])
	return n
}

func cleanINIError(msg string) string {
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "error") {
		return msg[i+2:]
	}
	return msg
}

func toCamel(s string) string {
	parts := strings.Split(s, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

func toSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- 编码 ----

// encodeTOML 使用 go-toml 编码。
func encodeTOML(v map[string]any) (string, error) {
	clean, err := sanitizeValue(v)
	if err != nil {
		return "", err
	}
	m, ok := clean.(map[string]any)
	if !ok {
		return "", &Error{Format: FormatTOML, Msg: "顶层必须是表"}
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.SetIndentTables(false)
	if err := enc.Encode(m); err != nil {
		return "", fmt.Errorf("生成 TOML 失败: %w", err)
	}
	out := normalizeNewline(buf.String())
	out = spaceSections(out)
	if err := ValidateTOML(out); err != nil {
		return "", fmt.Errorf("转换结果不是合法 TOML: %w", err)
	}
	return out, nil
}

// encodeYAML 使用 yaml.v3 编码（2 空格缩进）。
func encodeYAML(v map[string]any) (string, error) {
	clean, err := sanitizeValue(v)
	if err != nil {
		return "", err
	}
	m, ok := clean.(map[string]any)
	if !ok {
		return "", &Error{Format: FormatYAML, Msg: "顶层必须是映射"}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return "", fmt.Errorf("生成 YAML 失败: %w", err)
	}
	_ = enc.Close()
	return normalizeNewline(buf.String()), nil
}

// encodeJSON 使用标准库 encoding/json 编码。
func encodeJSON(v map[string]any) (string, error) {
	clean, err := sanitizeValue(v)
	if err != nil {
		return "", err
	}
	m, ok := clean.(map[string]any)
	if !ok {
		return "", &Error{Format: FormatJSON, Msg: "顶层必须是对象"}
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", fmt.Errorf("生成 JSON 失败: %w", err)
	}
	return normalizeNewline(string(out)), nil
}

// encodeINI 使用 ini.v1 编码。对 frpc 配置输出兼容旧版的 [common] + 代理段。
func encodeINI(v map[string]any) (string, error) {
	clean, err := sanitizeValue(v)
	if err != nil {
		return "", err
	}
	m, ok := clean.(map[string]any)
	if !ok {
		return "", &Error{Format: FormatINI, Msg: "顶层必须是映射"}
	}
	proxies, _ := m["proxies"].([]any)
	_, hasServer := m["serverAddr"]
	f := ini.Empty(ini.LoadOptions{IgnoreInlineComment: true})
	ini.PrettyFormat = true
	ini.PrettySection = false
	if hasServer || len(proxies) > 0 {
		if err := fillFrpINI(f, m, proxies); err != nil {
			return "", err
		}
	} else {
		fillGenericINI(f, m)
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return "", fmt.Errorf("生成 INI 失败: %w", err)
	}
	return spaceSections(buf.String()), nil
}

func iniScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(x))
		for _, it := range x {
			parts = append(parts, iniScalar(it))
		}
		return strings.Join(parts, ",")
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func orderedKeys(m map[string]any, priority []string) []string {
	seen := make(map[string]bool, len(priority))
	out := make([]string, 0, len(m))
	for _, k := range priority {
		if _, ok := m[k]; ok {
			out = append(out, k)
			seen[k] = true
		}
	}
	rest := make([]string, 0, len(m))
	for k := range m {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

var frpCommonOrder = []string{"serverAddr", "serverPort", "user", "auth", "transport", "webServer", "log", "loginFailExit", "dnsServer", "udpPacketSize"}

var frpProxyOrder = []string{"name", "type", "localIP", "localPort", "remotePort", "customDomains", "subdomain", "locations", "hostHeaderRewrite", "httpUser", "httpPassword", "secretKey", "allowUsers", "transport", "loadBalancer", "plugin", "healthCheck"}

func fillFrpINI(f *ini.File, m map[string]any, proxies []any) error {
	common := f.Section("common")
	setCommon := func(k string, v any) {
		if _, isMap := v.(map[string]any); isMap {
			return
		}
		common.NewKey(k, iniScalar(v))
	}
	for _, k := range orderedKeys(m, frpCommonOrder) {
		val := m[k]
		if k == "proxies" {
			continue
		}
		switch k {
		case "serverAddr":
			setCommon("server_addr", val)
		case "serverPort":
			setCommon("server_port", val)
		case "user":
			setCommon("user", val)
		case "loginFailExit":
			setCommon("login_fail_exit", val)
		case "udpPacketSize":
			setCommon("udp_packet_size", val)
		case "dnsServer":
			setCommon("dns_server", val)
		case "auth":
			if sub, ok := val.(map[string]any); ok {
				if x, ok := sub["method"]; ok {
					setCommon("authentication_method", x)
				}
				if x, ok := sub["token"]; ok {
					setCommon("token", x)
				}
				for _, sk := range sortedKeys(sub) {
					if sk == "method" || sk == "token" {
						continue
					}
					setCommon("auth_"+toSnake(sk), sub[sk])
				}
			}
		case "webServer":
			if sub, ok := val.(map[string]any); ok {
				if x, ok := sub["addr"]; ok {
					setCommon("admin_addr", x)
				}
				if x, ok := sub["port"]; ok {
					setCommon("admin_port", x)
				}
				if x, ok := sub["user"]; ok {
					setCommon("admin_user", x)
				}
				if x, ok := sub["password"]; ok {
					setCommon("admin_pwd", x)
				}
			}
		case "transport":
			if sub, ok := val.(map[string]any); ok {
				for _, sk := range sortedKeys(sub) {
					sv := sub[sk]
					switch sk {
					case "tls":
						if tls, ok := sv.(map[string]any); ok {
							writeLegacyTLS(setCommon, tls)
						}
					case "poolCount":
						setCommon("pool_count", sv)
					case "tcpMux":
						setCommon("tcp_mux", sv)
					case "tcpMuxKeepaliveInterval":
						setCommon("tcp_mux_keepalive_interval", sv)
					case "tcpMuxMaxStreams":
						setCommon("tcp_mux_max_streams", sv)
					case "heartbeatInterval":
						setCommon("heartbeat_interval", sv)
					case "heartbeatTimeout":
						setCommon("heartbeat_timeout", sv)
					case "dialServerTimeout":
						setCommon("connect_server_timeout", sv)
					case "protocol":
						setCommon("protocol", sv)
					case "httpProxy":
						setCommon("http_proxy", sv)
					case "httpsProxy":
						setCommon("https_proxy", sv)
					default:
						if _, isMap := sv.(map[string]any); !isMap {
							setCommon(toSnake(sk), sv)
						}
					}
				}
			}
		case "log":
			if sub, ok := val.(map[string]any); ok {
				if x, ok := sub["level"]; ok {
					setCommon("log_level", x)
				}
				if x, ok := sub["file"]; ok {
					setCommon("log_file", x)
				}
				if x, ok := sub["maxDays"]; ok {
					setCommon("log_max_days", x)
				}
				if x, ok := sub["to"]; ok {
					setCommon("log_to", x)
				}
				if x, ok := sub["disablePrintColor"]; ok {
					setCommon("disable_log_color", x)
				}
			}
		default:
			if _, isMap := val.(map[string]any); isMap {
				continue
			}
			setCommon(toSnake(k), val)
		}
	}

	for i, item := range proxies {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := p["name"].(string)
		if name == "" {
			name = "proxy" + strconv.Itoa(i+1)
		}
		sec := f.Section(name)
		for _, k := range orderedKeys(p, frpProxyOrder) {
			val := p[k]
			switch k {
			case "name":
				continue
			case "type":
				sec.NewKey("type", iniScalar(val))
			case "localIP":
				sec.NewKey("local_ip", iniScalar(val))
			case "localPort":
				sec.NewKey("local_port", iniScalar(val))
			case "remotePort":
				sec.NewKey("remote_port", iniScalar(val))
			case "customDomains":
				sec.NewKey("custom_domains", iniScalar(val))
			case "subdomain":
				sec.NewKey("subdomain", iniScalar(val))
			case "locations":
				sec.NewKey("locations", iniScalar(val))
			case "hostHeaderRewrite":
				sec.NewKey("host_header_rewrite", iniScalar(val))
			case "httpUser":
				sec.NewKey("http_user", iniScalar(val))
			case "httpPassword":
				sec.NewKey("http_password", iniScalar(val))
			case "secretKey":
				sec.NewKey("sk", iniScalar(val))
			case "allowUsers":
				sec.NewKey("allow_users", iniScalar(val))
			case "transport":
				if sub, ok := val.(map[string]any); ok {
					writeLegacyProxyTransport(sec, sub)
				}
			case "loadBalancer":
				if sub, ok := val.(map[string]any); ok {
					if x, ok := sub["group"]; ok {
						sec.NewKey("group", iniScalar(x))
					}
					if x, ok := sub["groupKey"]; ok {
						sec.NewKey("group_key", iniScalar(x))
					}
				}
			case "plugin":
				if sub, ok := val.(map[string]any); ok {
					for _, sk := range sortedKeys(sub) {
						if sk == "type" {
							sec.NewKey("plugin", iniScalar(sub[sk]))
						} else {
							sec.NewKey("plugin_"+toSnake(sk), iniScalar(sub[sk]))
						}
					}
				}
			case "healthCheck":
				if sub, ok := val.(map[string]any); ok {
					for _, sk := range sortedKeys(sub) {
						sec.NewKey("health_check_"+toSnake(sk), iniScalar(sub[sk]))
					}
				}
			default:
				if _, isMap := val.(map[string]any); isMap {
					continue
				}
				sec.NewKey(toSnake(k), iniScalar(val))
			}
		}
	}
	return nil
}

func writeLegacyTLS(set func(string, any), tls map[string]any) {
	if x, ok := tls["enable"]; ok {
		set("tls_enable", x)
	}
	if x, ok := tls["serverName"]; ok {
		set("tls_server_name", x)
	}
	if x, ok := tls["trustedCaFile"]; ok {
		set("tls_trusted_ca_file", x)
	}
	if x, ok := tls["certFile"]; ok {
		set("tls_cert_file", x)
	}
	if x, ok := tls["keyFile"]; ok {
		set("tls_key_file", x)
	}
	if x, ok := tls["disableCustomTlsFirstByte"]; ok {
		set("disable_custom_tls_first_byte", x)
	}
}

func writeLegacyProxyTransport(sec *ini.Section, sub map[string]any) {
	if x, ok := sub["useEncryption"]; ok {
		sec.NewKey("use_encryption", iniScalar(x))
	}
	if x, ok := sub["useCompression"]; ok {
		sec.NewKey("use_compression", iniScalar(x))
	}
	if x, ok := sub["bandwidthLimit"]; ok {
		sec.NewKey("bandwidth_limit", iniScalar(x))
	}
	if x, ok := sub["bandwidthLimitMode"]; ok {
		sec.NewKey("bandwidth_limit_mode", iniScalar(x))
	}
	if x, ok := sub["proxyProtocolVersion"]; ok {
		sec.NewKey("proxy_protocol_version", iniScalar(x))
	}
}

func fillGenericINI(f *ini.File, m map[string]any) {
	var walk func(prefix string, sub map[string]any)
	walk = func(prefix string, sub map[string]any) {
		for _, k := range sortedKeys(sub) {
			v := sub[k]
			name := k
			if prefix != "" {
				name = prefix + "." + k
			}
			switch x := v.(type) {
			case map[string]any:
				walk(name, x)
			case []any:
				if len(x) > 0 {
					if _, ok := x[0].(map[string]any); ok {
						for i, it := range x {
							item, ok := it.(map[string]any)
							if !ok {
								continue
							}
							secName, _ := item["name"].(string)
							if secName == "" {
								secName = fmt.Sprintf("%s_%d", name, i+1)
							}
							sec := f.Section(secName)
							for _, sk := range sortedKeys(item) {
								if _, isMap := item[sk].(map[string]any); isMap {
									continue
								}
								sec.NewKey(toSnake(sk), iniScalar(item[sk]))
							}
						}
						continue
					}
				}
				f.Section(ini.DefaultSection).NewKey(name, iniScalar(x))
			default:
				f.Section(ini.DefaultSection).NewKey(name, iniScalar(v))
			}
		}
	}
	walk("", m)
}

func sanitizeValue(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case map[string]any:
		out := make(map[string]any, len(x))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			cv, err := sanitizeValue(x[k])
			if err != nil {
				return nil, err
			}
			out[k] = cv
		}
		return out, nil
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			cv, err := sanitizeValue(item)
			if err != nil {
				return nil, err
			}
			out = append(out, cv)
		}
		return out, nil
	default:
		return v, nil
	}
}
