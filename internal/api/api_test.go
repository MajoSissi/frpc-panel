package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"frpc-panel/internal/binary"
	"frpc-panel/internal/logs"
	"frpc-panel/internal/runner"
	"frpc-panel/internal/store"
)

type testEnv struct {
	srv *httptest.Server
	dir string
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	lm := logs.New(dir, 10, 5, 30)
	bm := binary.NewManager(dir)
	rn := runner.New(dir, lm, bm.BinPath())
	s := New(Options{Store: st, Runner: rn, Logs: lm, Binary: bm, DataDir: dir})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ts.Close()
		st.Close()
	})
	return &testEnv{srv: ts, dir: dir}
}

func (e *testEnv) do(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rd)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func TestHealth(t *testing.T) {
	e := newEnv(t)
	code, body := e.do(t, http.MethodGet, "/api/health", nil)
	if code != 200 || body["ok"] != true {
		t.Fatalf("health: code=%d body=%v", code, body)
	}
}

func TestGroupsCRUD(t *testing.T) {
	e := newEnv(t)

	code, g := e.do(t, http.MethodPost, "/api/groups", map[string]any{"name": "生产"})
	if code != 201 {
		t.Fatalf("create group: code=%d body=%v", code, g)
	}
	id := int64(g["id"].(float64))

	// 重名冲突
	if code, _ := e.do(t, http.MethodPost, "/api/groups", map[string]any{"name": "生产"}); code != 409 {
		t.Fatalf("duplicate group: want 409, got %d", code)
	}

	code, _ = e.do(t, http.MethodPut, "/api/groups/"+itoa(id), map[string]any{"name": "生产环境"})
	if code != 200 {
		t.Fatalf("update group: code=%d", code)
	}

	// 创建实例并归入分组，删除分组后实例应变为未分组（0）
	code, inst := e.do(t, http.MethodPost, "/api/instances", map[string]any{"name": "web", "groupId": id})
	if code != 201 {
		t.Fatalf("create instance: code=%d body=%v", code, inst)
	}
	if code, _ := e.do(t, http.MethodDelete, "/api/groups/"+itoa(id), nil); code != 204 {
		t.Fatalf("delete group: code=%d", code)
	}
	_, got := e.do(t, http.MethodGet, "/api/instances/"+inst["id"].(string), nil)
	if got["groupId"].(float64) != 0 {
		t.Fatalf("instance group after delete: %v", got["groupId"])
	}
}

func TestInstanceLifecycleConfig(t *testing.T) {
	e := newEnv(t)

	code, inst := e.do(t, http.MethodPost, "/api/instances", map[string]any{"name": "demo"})
	if code != 201 {
		t.Fatalf("create instance: code=%d body=%v", code, inst)
	}
	id := inst["id"].(string)

	// 默认配置为合法 TOML
	code, cfg := e.do(t, http.MethodGet, "/api/instances/"+id+"/config", nil)
	if code != 200 || cfg["config"] == "" {
		t.Fatalf("get config: code=%d body=%v", code, cfg)
	}

	// 非法 TOML 返回 400 且带行号
	code, errBody := e.do(t, http.MethodPut, "/api/instances/"+id+"/config", map[string]any{"config": "serverAddr = 1\n[bad\n"})
	if code != 400 {
		t.Fatalf("invalid toml: want 400 got %d body=%v", code, errBody)
	}

	// 合法配置可保存
	good := "serverAddr = \"127.0.0.1\"\nserverPort = 7000\n"
	code, saved := e.do(t, http.MethodPut, "/api/instances/"+id+"/config", map[string]any{"config": good})
	if code != 200 || saved["config"] != good {
		t.Fatalf("save config: code=%d body=%v", code, saved)
	}

	// YAML 导入转换为 TOML
	code, conv := e.do(t, http.MethodPost, "/api/instances/"+id+"/convert", map[string]any{
		"format":  "yaml",
		"content": "serverAddr: 1.2.3.4\nserverPort: 7000\nproxies:\n  - name: web\n    type: tcp\n    localPort: 80\n",
	})
	if code != 200 {
		t.Fatalf("convert yaml: code=%d body=%v", code, conv)
	}
	text := conv["config"].(string)
	if !bytes.Contains([]byte(text), []byte("serverAddr = '1.2.3.4'")) || !bytes.Contains([]byte(text), []byte("[[proxies]]")) {
		t.Fatalf("unexpected converted toml:\n%s", text)
	}

	// 非法 YAML 返回带行号错误
	code, errBody = e.do(t, http.MethodPost, "/api/instances/"+id+"/convert", map[string]any{
		"format":  "yaml",
		"content": "a: [1, 2\n",
	})
	if code != 400 || errBody["error"] == "" {
		t.Fatalf("invalid yaml: code=%d body=%v", code, errBody)
	}

	// 二进制缺失时启动应返回 400
	if code, _ := e.do(t, http.MethodPost, "/api/instances/"+id+"/start", nil); code != 400 {
		t.Fatalf("start without binary: want 400 got %d", code)
	}

	// 删除实例
	if code, _ := e.do(t, http.MethodDelete, "/api/instances/"+id, nil); code != 204 {
		t.Fatalf("delete instance: code=%d", code)
	}
}

func TestSettingsAndTemplate(t *testing.T) {
	e := newEnv(t)

	code, st := e.do(t, http.MethodGet, "/api/settings", nil)
	if code != 200 || st["logRetentionDays"].(float64) != 7 || st["logMaxSizeMB"].(float64) != 5 {
		t.Fatalf("get settings: code=%d body=%v", code, st)
	}
	code, st = e.do(t, http.MethodPut, "/api/settings", map[string]any{
		"logRetentionDays": 7,
		"logMaxSizeMB":     20,
	})
	if code != 200 || st["logRetentionDays"].(float64) != 7 || st["logMaxSizeMB"].(float64) != 20 {
		t.Fatalf("put settings: code=%d body=%v", code, st)
	}

	code, tpl := e.do(t, http.MethodGet, "/api/templates/frpc", nil)
	if code != 200 || tpl["config"] == "" {
		t.Fatalf("template: code=%d body=%v", code, tpl)
	}
}

func TestLogsEndpoints(t *testing.T) {
	e := newEnv(t)
	_, inst := e.do(t, http.MethodPost, "/api/instances", map[string]any{"name": "logdemo"})
	id := inst["id"].(string)

	code, body := e.do(t, http.MethodGet, "/api/instances/"+id+"/logs?limit=10", nil)
	if code != 200 {
		t.Fatalf("get logs: code=%d body=%v", code, body)
	}
	code, _ = e.do(t, http.MethodGet, "/api/instances/"+id+"/logs/files", nil)
	if code != 200 {
		t.Fatalf("log files: code=%d", code)
	}
	code, _ = e.do(t, http.MethodDelete, "/api/instances/"+id+"/logs", nil)
	if code != 204 {
		t.Fatalf("clean logs: code=%d", code)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
