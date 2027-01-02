package config

import (
	"fmt"
	"regexp"
	"strings"
)

var validLogLevels = map[string]bool{
	"trace": true,
	"debug": true,
	"info":  true,
	"warn":  true,
	"error": true,
}

// SetLogLevel 就地修改配置文本中的日志级别（log.level），保持其余内容、注释与字段顺序不变。
// 支持 TOML / YAML / JSON / INI；找不到 level 时按各格式惯例插入。
func SetLogLevel(src string, format Format, level string) (string, error) {
	level = strings.ToLower(strings.TrimSpace(level))
	if !validLogLevels[level] {
		return "", &Error{Format: format, Msg: "不支持的日志级别: " + level}
	}
	switch format {
	case FormatTOML:
		return setTOMLLogLevel(src, level), nil
	case FormatYAML:
		return setYAMLLogLevel(src, level)
	case FormatJSON:
		return setJSONLogLevel(src, level)
	case FormatINI:
		return setINILogLevel(src, level), nil
	default:
		return "", &Error{Format: format, Msg: "不支持的配置格式"}
	}
}

// GetLogLevel 读取配置文本中的日志级别（log.level），未配置时返回 info。
func GetLogLevel(src string, format Format) (string, error) {
	v, err := parseConfig(src, format)
	if err != nil {
		return "", err
	}
	return logLevelFromValue(v), nil
}

func logLevelFromValue(v map[string]any) string {
	if log, ok := v["log"].(map[string]any); ok {
		if lv, ok := log["level"].(string); ok && lv != "" {
			return strings.ToLower(lv)
		}
	}
	return "info"
}

// ---- 行文本工具 ----

type textLine struct {
	text string
	eol  string
}

func splitTextLines(s string) []textLine {
	var out []textLine
	for len(s) > 0 {
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			out = append(out, textLine{text: strings.TrimSuffix(s, "\r")})
			break
		}
		line := s[:idx]
		eol := "\n"
		if strings.HasSuffix(line, "\r") {
			line = line[:len(line)-1]
			eol = "\r\n"
		}
		out = append(out, textLine{text: line, eol: eol})
		s = s[idx+1:]
	}
	return out
}

func joinTextLines(lines []textLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return b.String()
}

// addTextLine 在 at 位置插入一行；位于末尾时自动为上一行补换行。
func addTextLine(lines []textLine, at int, text, eol string) []textLine {
	if at >= len(lines) {
		if len(lines) > 0 && lines[len(lines)-1].eol == "" {
			lines[len(lines)-1].eol = eol
		}
		return append(lines, textLine{text: text})
	}
	nl := textLine{text: text, eol: eol}
	out := make([]textLine, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, nl)
	out = append(out, lines[at:]...)
	return out
}

// replaceScalar 替换一行中 `key = value` 的值部分，保留缩进、引号风格与行尾注释。
// defaultQuote 为 0 时原值无引号则保持无引号，否则使用指定引号。
func replaceScalar(raw, val string, defaultQuote byte) string {
	body := strings.TrimLeft(raw, " \t")
	lead := raw[:len(raw)-len(body)]
	if len(body) > 0 && (body[0] == '"' || body[0] == '\'') {
		q := body[0]
		if end := strings.IndexByte(body[1:], q); end >= 0 {
			return lead + string(q) + val + string(q) + body[end+2:]
		}
	}
	tail := ""
	if i := strings.IndexAny(body, " \t#"); i >= 0 {
		tail = body[i:]
	}
	if defaultQuote == 0 {
		return lead + val + tail
	}
	return lead + string(defaultQuote) + val + string(defaultQuote) + tail
}

// ---- TOML ----

var (
	tomlDottedLogLevel = regexp.MustCompile(`^(\s*log\.level\s*=\s*)(.*)$`)
	tomlLevelKey       = regexp.MustCompile(`^(\s*level\s*=\s*)(.*)$`)
)

func setTOMLLogLevel(src, level string) string {
	lines := splitTextLines(src)
	eol := "\n"
	if len(lines) > 0 && lines[0].eol != "" {
		eol = lines[0].eol
	}
	for i := range lines {
		if m := tomlDottedLogLevel.FindStringSubmatch(lines[i].text); m != nil {
			lines[i].text = m[1] + replaceScalar(m[2], level, '"')
			return joinTextLines(lines)
		}
	}
	inLog := false
	logIdx := -1
	for i := range lines {
		t := strings.TrimSpace(lines[i].text)
		if strings.HasPrefix(t, "[") {
			inLog = strings.TrimSpace(stripComment(t)) == "[log]"
			if inLog {
				logIdx = i
			}
			continue
		}
		if !inLog {
			continue
		}
		if m := tomlLevelKey.FindStringSubmatch(lines[i].text); m != nil {
			lines[i].text = m[1] + replaceScalar(m[2], level, '"')
			return joinTextLines(lines)
		}
	}
	if logIdx >= 0 {
		lines = addTextLine(lines, logIdx+1, fmt.Sprintf(`level = "%s"`, level), eol)
		return joinTextLines(lines)
	}
	// 无 log 配置：插入到首个表头之前（顶层键区域）
	at := len(lines)
	for i := range lines {
		if strings.HasPrefix(strings.TrimSpace(lines[i].text), "[") {
			at = i
			break
		}
	}
	lines = addTextLine(lines, at, fmt.Sprintf(`log.level = "%s"`, level), eol)
	if at < len(lines)-1 {
		lines = addTextLine(lines, at+1, "", eol)
	}
	return joinTextLines(lines)
}

func stripComment(t string) string {
	if i := strings.IndexByte(t, '#'); i >= 0 {
		return t[:i]
	}
	return t
}

// ---- YAML ----

var (
	yamlLogKey    = regexp.MustCompile(`^log:\s*(#.*)?$`)
	yamlLevelKey  = regexp.MustCompile(`^(\s+level\s*:\s*)(.*)$`)
	yamlInlineLog = regexp.MustCompile(`^(\s*log\s*:\s*\{)(.*)(\}\s*(?:#.*)?)$`)
)

func setYAMLLogLevel(src, level string) (string, error) {
	lines := splitTextLines(src)
	eol := "\n"
	if len(lines) > 0 && lines[0].eol != "" {
		eol = lines[0].eol
	}
	for i := range lines {
		text := lines[i].text
		trimmed := strings.TrimSpace(text)
		if yamlLogKey.MatchString(trimmed) {
			indent := len(text) - len(strings.TrimLeft(text, " "))
			// 查找块内已有的 level
			j := i + 1
			for j < len(lines) {
				t := lines[j].text
				if strings.TrimSpace(t) == "" {
					j++
					continue
				}
				cur := len(t) - len(strings.TrimLeft(t, " "))
				if cur <= indent {
					break
				}
				if m := yamlLevelKey.FindStringSubmatch(t); m != nil {
					lines[j].text = m[1] + replaceScalar(m[2], level, 0)
					return joinTextLines(lines), nil
				}
				j++
			}
			// 块内无 level：插入到块首
			lines = addTextLine(lines, i+1, strings.Repeat(" ", indent+2)+"level: "+level, eol)
			return joinTextLines(lines), nil
		}
		if m := yamlInlineLog.FindStringSubmatch(text); m != nil {
			inner := m[2]
			if lm := regexp.MustCompile(`(level\s*:\s*)("[^"]*"|'[^']*'|[^,}]+)`).FindStringSubmatch(inner); lm != nil {
				inner = strings.Replace(inner, lm[0], lm[1]+replaceScalar(lm[2], level, 0), 1)
			} else if strings.TrimSpace(inner) != "" {
				inner = " level: " + level + "," + inner
			} else {
				inner = " level: " + level + " "
			}
			lines[i].text = m[1] + inner + m[3]
			return joinTextLines(lines), nil
		}
	}
	// 无 log 键：追加到文件末尾
	lines = addTextLine(lines, len(lines), "log:", eol)
	lines = addTextLine(lines, len(lines), "  level: "+level, eol)
	return joinTextLines(lines), nil
}

// ---- JSON ----

var (
	jsonLogObject = regexp.MustCompile(`"log"\s*:\s*\{`)
	jsonLogAny    = regexp.MustCompile(`"log"\s*:`)
	jsonLevelVal  = regexp.MustCompile(`("level"\s*:\s*)("(?:[^"\\]|\\.)*")`)
)

func setJSONLogLevel(src, level string) (string, error) {
	root := strings.IndexByte(src, '{')
	if root < 0 {
		return "", &Error{Format: FormatJSON, Msg: "顶层必须是对象"}
	}
	if loc := jsonLogObject.FindStringIndex(src); loc != nil {
		open := loc[1] - 1
		end := jsonObjectEnd(src, open)
		if end < 0 {
			return "", &Error{Format: FormatJSON, Msg: "log 对象未闭合"}
		}
		obj := src[open+1 : end]
		if m := jsonLevelVal.FindStringSubmatchIndex(obj); m != nil {
			newObj := obj[:m[4]] + `"` + level + `"` + obj[m[5]:]
			return src[:open+1] + newObj + src[end:], nil
		}
		insert := `"level": "` + level + `"`
		if strings.TrimSpace(obj) != "" {
			insert += ", "
		}
		return src[:open+1] + insert + obj + src[end:], nil
	}
	if jsonLogAny.MatchString(src) {
		return "", &Error{Format: FormatJSON, Msg: "log 不是对象，无法设置日志级别"}
	}
	// 无 log 键：作为根对象首个键插入
	if strings.TrimSpace(src[root+1:]) == "}" || strings.TrimSpace(src[root+1:]) == "}\n" {
		return src[:root+1] + `"log": {"level": "` + level + `"}` + src[root+1:], nil
	}
	insert := "\n  \"log\": {\n    \"level\": \"" + level + "\"\n  },"
	return src[:root+1] + insert + src[root+1:], nil
}

// jsonObjectEnd 返回从 open（'{' 的下标）开始的 JSON 对象的结束下标。
func jsonObjectEnd(s string, open int) int {
	depth := 0
	inStr := false
	esc := false
	for i := open; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// ---- INI ----

var iniLogLevelKey = regexp.MustCompile(`^(\s*(?i:log_level|log\.level)\s*=\s*)(.*)$`)

func setINILogLevel(src, level string) string {
	lines := splitTextLines(src)
	eol := "\n"
	if len(lines) > 0 && lines[0].eol != "" {
		eol = lines[0].eol
	}
	for i := range lines {
		if m := iniLogLevelKey.FindStringSubmatch(lines[i].text); m != nil {
			lines[i].text = m[1] + replaceScalar(m[2], level, 0)
			return joinTextLines(lines)
		}
	}
	// 通用 INI 也可能写成 [log] + level = ...
	inLog := false
	logIdx := -1
	for i := range lines {
		t := strings.TrimSpace(stripINIComment(lines[i].text))
		if strings.HasPrefix(t, "[") {
			inLog = strings.EqualFold(t, "[log]")
			if inLog {
				logIdx = i
			}
			continue
		}
		if !inLog {
			continue
		}
		if m := tomlLevelKey.FindStringSubmatch(lines[i].text); m != nil {
			lines[i].text = m[1] + replaceScalar(m[2], level, 0)
			return joinTextLines(lines)
		}
	}
	if logIdx >= 0 {
		lines = addTextLine(lines, logIdx+1, "level = "+level, eol)
		return joinTextLines(lines)
	}
	// 插入到 [common] 段首
	for i := range lines {
		t := strings.TrimSpace(lines[i].text)
		if strings.EqualFold(strings.TrimSpace(stripComment(stripINIComment(t))), "[common]") {
			lines = addTextLine(lines, i+1, "log_level = "+level, eol)
			return joinTextLines(lines)
		}
	}
	// 无 [common]：插入到首个段头之前（DEFAULT 段）
	at := len(lines)
	for i := range lines {
		if strings.HasPrefix(strings.TrimSpace(lines[i].text), "[") {
			at = i
			break
		}
	}
	lines = addTextLine(lines, at, "log_level = "+level, eol)
	return joinTextLines(lines)
}

func stripINIComment(t string) string {
	if i := strings.IndexAny(t, ";#"); i >= 0 {
		return t[:i]
	}
	return t
}
