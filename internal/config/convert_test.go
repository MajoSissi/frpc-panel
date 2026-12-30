package config

import (
	"strings"
	"testing"
)

const sampleTOML = `serverAddr = "1.2.3.4"
serverPort = 7000
auth.token = "secret"

[[proxies]]
name = "web"
type = "tcp"
localIP = "127.0.0.1"
localPort = 8080
remotePort = 6000
`

func TestConvertToRoundTrip(t *testing.T) {
	for _, f := range []Format{FormatYAML, FormatJSON, FormatINI} {
		out, err := ConvertTo(sampleTOML, FormatTOML, f)
		if err != nil {
			t.Fatalf("toml -> %s: %v", f, err)
		}
		if strings.TrimSpace(out) == "" {
			t.Fatalf("toml -> %s: empty output", f)
		}
		back, err := ConvertTo(out, f, FormatTOML)
		if err != nil {
			t.Fatalf("%s -> toml: %v\n%s", f, err, out)
		}
		if !strings.Contains(back, "serverAddr") || !strings.Contains(back, "[[proxies]]") || !strings.Contains(back, "localPort") {
			t.Fatalf("%s -> toml lost fields:\n%s", f, back)
		}
	}
}

func TestConvertToBetweenNonTOML(t *testing.T) {
	yamlSrc := "serverAddr: 1.2.3.4\nserverPort: 7000\nproxies:\n  - name: web\n    type: tcp\n    localPort: 80\n"
	jsonOut, err := ConvertTo(yamlSrc, FormatYAML, FormatJSON)
	if err != nil {
		t.Fatalf("yaml -> json: %v", err)
	}
	if !strings.Contains(jsonOut, `"serverAddr": "1.2.3.4"`) {
		t.Fatalf("unexpected json:\n%s", jsonOut)
	}
	yamlBack, err := ConvertTo(jsonOut, FormatJSON, FormatYAML)
	if err != nil {
		t.Fatalf("json -> yaml: %v", err)
	}
	if !strings.Contains(yamlBack, "serverAddr: 1.2.3.4") {
		t.Fatalf("unexpected yaml:\n%s", yamlBack)
	}
}

func TestConvertRichRoundTrip(t *testing.T) {
	src := `serverAddr = "x.com"
serverPort = 7000
auth.method = "token"
auth.token = "tok"
transport.tls.enable = true
transport.tls.serverName = "x.com"
transport.poolCount = 5
log.level = "info"
webServer.addr = "127.0.0.1"
webServer.port = 7400

[[proxies]]
name = "ssh"
type = "tcp"
localIP = "127.0.0.1"
localPort = 22
remotePort = 6000
transport.useEncryption = true

[[proxies]]
name = "web"
type = "http"
customDomains = ["a.com"]
localPort = 8080
`
	for _, f := range []Format{FormatYAML, FormatJSON, FormatINI} {
		out, err := ConvertTo(src, FormatTOML, f)
		if err != nil {
			t.Fatalf("toml -> %s: %v", f, err)
		}
		back, err := ConvertTo(out, f, FormatTOML)
		if err != nil {
			t.Fatalf("%s -> toml: %v\n%s", f, err, out)
		}
		for _, want := range []string{"serverAddr", "auth", "transport", "poolCount", "webServer", "localPort", "customDomains"} {
			if !strings.Contains(back, want) {
				t.Fatalf("%s roundtrip lost %q:\n%s\nsource %s:\n%s", f, want, back, f, out)
			}
		}
		if strings.Contains(back, "localIP = ''") {
			t.Fatalf("%s roundtrip produced empty localIP:\n%s", f, back)
		}
	}
}

func TestYAMLIndentIsTwoSpaces(t *testing.T) {
	out, err := ConvertTo(sampleTOML, FormatTOML, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\nproxies:\n  - ") {
		t.Fatalf("yaml 缩进不是 2 空格:\n%s", out)
	}
	if strings.Contains(out, "\nproxies:\n    - ") {
		t.Fatalf("yaml 缩进仍为 4 空格:\n%s", out)
	}
}
