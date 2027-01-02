package config

import (
	"strings"
	"testing"
)

func TestSetLogLevelTOMLPreservesFormat(t *testing.T) {
	src := `# 顶部注释
serverAddr = "1.2.3.4" # 服务器
serverPort = 7000
log.level = "info" # 默认

[[proxies]]
name = "web"
type = "tcp"
`
	out, err := SetLogLevel(src, FormatTOML, "debug")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `log.level = "debug" # 默认`) {
		t.Fatalf("value/comment not preserved:\n%s", out)
	}
	if !strings.Contains(out, "# 顶部注释") || !strings.Contains(out, `serverAddr = "1.2.3.4" # 服务器`) {
		t.Fatalf("unrelated content changed:\n%s", out)
	}
	if lv, _ := GetLogLevel(out, FormatTOML); lv != "debug" {
		t.Fatalf("GetLogLevel = %q", lv)
	}
}

func TestSetLogLevelTOMLTableAndInsert(t *testing.T) {
	src := "serverAddr = \"x\"\n\n[log]\nfile = \"a.log\"\n\n[webServer]\nport = 1\n"
	out, err := SetLogLevel(src, FormatTOML, "warn")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "[log]\nlevel = \"warn\"\nfile = \"a.log\"") {
		t.Fatalf("expected level inserted into [log]:\n%s", out)
	}

	noLog := "serverAddr = \"x\"\nserverPort = 1\n\n[[proxies]]\nname = \"a\"\n"
	out2, err := SetLogLevel(noLog, FormatTOML, "error")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out2, "log.level = \"error\"") {
		t.Fatalf("expected log.level inserted:\n%s", out2)
	}
	if lv, _ := GetLogLevel(out2, FormatTOML); lv != "error" {
		t.Fatalf("GetLogLevel = %q", lv)
	}
}

func TestSetLogLevelYAML(t *testing.T) {
	src := `# comment
serverAddr: 1.2.3.4
log:
  # 日志设置
  file: a.log
  level: info
proxies:
  - name: web
    type: tcp
`
	out, err := SetLogLevel(src, FormatYAML, "trace")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "level: trace") || !strings.Contains(out, "# 日志设置") || !strings.Contains(out, "# comment") {
		t.Fatalf("yaml update failed:\n%s", out)
	}
	v, err := parseConfig(out, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	if lv := logLevelFromValue(v); lv != "trace" {
		t.Fatalf("level = %q", lv)
	}
}

func TestSetLogLevelYAMLInsert(t *testing.T) {
	src := "serverAddr: 1.2.3.4\nproxies:\n  - name: web\n    type: tcp\n"
	out, err := SetLogLevel(src, FormatYAML, "debug")
	if err != nil {
		t.Fatal(err)
	}
	v, err := parseConfig(out, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	if lv := logLevelFromValue(v); lv != "debug" {
		t.Fatalf("level = %q\n%s", lv, out)
	}
}

func TestSetLogLevelJSON(t *testing.T) {
	src := `{
  "serverAddr": "1.2.3.4",
  "log": {
    "file": "a.log",
    "level": "info"
  },
  "proxies": [
    {"name": "web", "type": "tcp"}
  ]
}
`
	out, err := SetLogLevel(src, FormatJSON, "warn")
	if err != nil {
		t.Fatal(err)
	}
	v, err := parseConfig(out, FormatJSON)
	if err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if lv := logLevelFromValue(v); lv != "warn" {
		t.Fatalf("level = %q\n%s", lv, out)
	}
	if !strings.Contains(out, `"file": "a.log"`) {
		t.Fatalf("unrelated fields changed:\n%s", out)
	}

	// 无 log 键时插入
	noLog := "{\n  \"serverAddr\": \"x\"\n}\n"
	out2, err := SetLogLevel(noLog, FormatJSON, "error")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := parseConfig(out2, FormatJSON)
	if err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out2)
	}
	if lv := logLevelFromValue(v2); lv != "error" {
		t.Fatalf("level = %q\n%s", lv, out2)
	}
}

func TestSetLogLevelINI(t *testing.T) {
	src := `[common]
server_addr = 1.2.3.4
server_port = 7000
log_level = info

[web]
type = tcp
local_port = 8080
`
	out, err := SetLogLevel(src, FormatINI, "debug")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "log_level = debug") {
		t.Fatalf("ini update failed:\n%s", out)
	}
	v, err := parseConfig(out, FormatINI)
	if err != nil {
		t.Fatal(err)
	}
	if lv := logLevelFromValue(v); lv != "debug" {
		t.Fatalf("level = %q\n%s", lv, out)
	}

	// 无 log_level 时插入到 [common]
	noLevel := "[common]\nserver_addr = 1.2.3.4\n"
	out2, err := SetLogLevel(noLevel, FormatINI, "warn")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := parseConfig(out2, FormatINI)
	if err != nil {
		t.Fatal(err)
	}
	if lv := logLevelFromValue(v2); lv != "warn" {
		t.Fatalf("level = %q\n%s", lv, out2)
	}
}

func TestSetLogLevelRejectsInvalid(t *testing.T) {
	if _, err := SetLogLevel("log.level = \"info\"\n", FormatTOML, "verbose"); err == nil {
		t.Fatal("expected error for invalid level")
	}
}
