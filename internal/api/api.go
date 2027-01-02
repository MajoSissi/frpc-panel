package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"frpc-panel/internal/binary"
	"frpc-panel/internal/config"
	"frpc-panel/internal/logs"
	"frpc-panel/internal/model"
	"frpc-panel/internal/runner"
	"frpc-panel/internal/store"
)

// Server 提供 HTTP API 与内嵌前端。
type Server struct {
	store   *store.Store
	runner  *runner.Runner
	logs    *logs.Manager
	bin     *binary.Manager
	dataDir string
	router  chi.Router
	webFS   fs.FS
}

// Options 是 Server 构造参数。
type Options struct {
	Store   *store.Store
	Runner  *runner.Runner
	Logs    *logs.Manager
	Binary  *binary.Manager
	DataDir string
	WebFS   fs.FS
}

// New 创建路由。
func New(opt Options) *Server {
	s := &Server{
		store:   opt.Store,
		runner:  opt.Runner,
		logs:    opt.Logs,
		bin:     opt.Binary,
		dataDir: opt.DataDir,
		webFS:   opt.WebFS,
	}
	s.router = s.routes()
	return s
}

// Handler 返回 HTTP 处理器。
func (s *Server) Handler() http.Handler { return s.router }

func (s *Server) routes() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(corsMiddleware)

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC().Format(time.RFC3339)})
		})

		// 分组
		r.Get("/groups", s.listGroups)
		r.Post("/groups", s.createGroup)
		r.Put("/groups/{id}", s.updateGroup)
		r.Delete("/groups/{id}", s.deleteGroup)

		// 实例
		r.Get("/instances", s.listInstances)
		r.Post("/instances", s.createInstance)
		r.Get("/instances/{id}", s.getInstance)
		r.Put("/instances/{id}", s.updateInstance)
		r.Delete("/instances/{id}", s.deleteInstance)
		r.Get("/instances/{id}/config", s.getConfig)
		r.Put("/instances/{id}/config", s.putConfig)
		r.Post("/instances/{id}/log-level", s.setLogLevel)
		r.Post("/instances/{id}/convert", s.convertConfig)
		r.Post("/instances/{id}/start", s.startInstance)
		r.Post("/instances/{id}/stop", s.stopInstance)
		r.Post("/instances/{id}/restart", s.restartInstance)

		// 日志
		r.Get("/instances/{id}/logs", s.getLogs)
		r.Get("/instances/{id}/logs/stream", s.streamLogs)
		r.Get("/instances/{id}/logs/export", s.exportLogs)
		r.Get("/instances/{id}/logs/files", s.listLogFiles)
		r.Delete("/instances/{id}/logs", s.cleanLogs)

		// 二进制
		r.Get("/binary", s.getBinary)

		// 设置
		r.Get("/settings", s.getSettings)
		r.Put("/settings", s.putSettings)

		// frpc 官方配置模板（便于新建实例）
		r.Get("/templates/frpc", s.getTemplate)
	})

	// 静态资源（内嵌 WebUI，前端路由回退 index.html）
	if s.webFS != nil {
		fileHandler := http.FileServer(http.FS(s.webFS))
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusNotFound, "接口不存在")
				return
			}
			p := strings.TrimPrefix(r.URL.Path, "/")
			if p != "" {
				if f, err := s.webFS.Open(p); err == nil {
					st, _ := f.Stat()
					f.Close()
					if st != nil && !st.IsDir() {
						fileHandler.ServeHTTP(w, r)
						return
					}
				}
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileHandler.ServeHTTP(w, r2)
		})
	}
	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- 通用响应 ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func readJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

// ---- 分组 ----

func (s *Server) listGroups(w http.ResponseWriter, _ *http.Request) {
	gs, err := s.store.ListGroups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gs)
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	g, err := s.store.CreateGroup(req.Name)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, store.ErrDuplicate) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的分组 ID")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	g, err := s.store.UpdateGroup(id, req.Name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "分组不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的分组 ID")
		return
	}
	err = s.store.DeleteGroup(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "分组不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- 实例 ----

func (s *Server) views() ([]model.InstanceView, error) {
	list, err := s.store.ListInstances()
	if err != nil {
		return nil, err
	}
	out := make([]model.InstanceView, 0, len(list))
	for _, i := range list {
		out = append(out, model.InstanceView{Instance: i, RuntimeState: s.runner.State(i.ID)})
	}
	return out, nil
}

func (s *Server) listInstances(w http.ResponseWriter, _ *http.Request) {
	views, err := s.views()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, views)
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

const defaultConfig = `serverAddr = "127.0.0.1"
serverPort = 7000
loginFailExit = false

# webServer 供面板读取隧道状态，请保留
webServer.addr = "127.0.0.1"
webServer.port = 7400
webServer.user = "admin"
webServer.password = "admin"

[[proxies]]
name = "example-tcp"
type = "tcp"
localIP = "127.0.0.1"
localPort = 22
remotePort = 6000
`

func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		GroupID   int64  `json:"groupId"`
		Autostart bool   `json:"autostart"`
		Config    string `json:"config"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "实例名称不能为空")
		return
	}
	if req.Config == "" {
		req.Config = defaultConfig
	} else if err := config.ValidateTOML(req.Config); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := newID()
	var createdAt string
	_, err := func() (model.Instance, error) {
		inst := model.Instance{ID: id, Name: req.Name, GroupID: req.GroupID, Autostart: req.Autostart}
		created, err := s.store.CreateInstance(inst)
		if err != nil {
			return created, err
		}
		createdAt = created.CreatedAt
		return created, nil
	}()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Join(s.dataDir, "configs"), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(s.runner.ConfigPath(id), []byte(strings.ReplaceAll(req.Config, "\r\n", "\n")), 0o644); err != nil {
		// 回滚元数据
		_ = s.store.DeleteInstance(id)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	inst, _ := s.store.GetInstance(id)
	_ = createdAt
	writeJSON(w, http.StatusCreated, model.InstanceView{Instance: inst, RuntimeState: s.runner.State(id)})
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	inst, err := s.store.GetInstance(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.InstanceView{Instance: inst, RuntimeState: s.runner.State(id)})
}

func (s *Server) updateInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Name      string `json:"name"`
		GroupID   int64  `json:"groupId"`
		Autostart *bool  `json:"autostart"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	cur, err := s.store.GetInstance(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	autostart := cur.Autostart
	if req.Autostart != nil {
		autostart = *req.Autostart
	}
	inst, err := s.store.UpdateInstance(id, req.Name, req.GroupID, autostart)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.InstanceView{Instance: inst, RuntimeState: s.runner.State(id)})
}

func (s *Server) deleteInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	s.runner.Remove(id)
	if err := s.store.DeleteInstance(id); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.Remove(s.runner.ConfigPath(id))
	_ = s.logs.Remove(id)
	w.WriteHeader(http.StatusNoContent)
}

// ---- 配置 ----

func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	data, err := os.ReadFile(s.runner.ConfigPath(id))
	if err != nil {
		writeError(w, http.StatusNotFound, "配置文件不存在")
		return
	}
	resp := map[string]any{"config": string(data), "format": "toml"}
	if format, raw, hash, ok, err := s.store.GetConfigView(id); err == nil && ok {
		// 只有服务端 TOML 未被外部改动时才恢复用户原文；否则只保留格式，由前端从 TOML 转换
		resp["format"] = format
		if hash == tomlHash(string(data)) {
			resp["raw"] = raw
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func tomlHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	var req struct {
		Config string `json:"config"`
		Format string `json:"format"`
		Raw    string `json:"raw"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if status, err := s.saveConfigText(id, req.Config, req.Format, req.Raw); err != nil {
		writeError(w, status, err.Error())
		return
	}
	content := strings.ReplaceAll(req.Config, "\r\n", "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	writeJSON(w, http.StatusOK, map[string]any{"config": content})
}

// saveConfigText 校验并原子写入实例 TOML；viewFormat/viewRaw 为非 TOML 时同步保存编辑视图。
// 返回建议的 HTTP 状态码。
func (s *Server) saveConfigText(id, tomlContent, viewFormat, viewRaw string) (int, error) {
	if err := config.ValidateTOML(tomlContent); err != nil {
		return http.StatusBadRequest, err
	}
	content := strings.ReplaceAll(tomlContent, "\r\n", "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	// 用 frpc verify 校验语义（类型错误等），通过临时文件避免改动现有配置；
	// 二进制尚未下载时跳过语义校验，仅做 TOML 语法校验。
	if _, statErr := os.Stat(s.bin.BinPath()); statErr == nil {
		if tmp, err := os.CreateTemp(filepath.Dir(s.runner.ConfigPath(id)), ".verify-*.toml"); err == nil {
			tmpName := tmp.Name()
			_, werr := tmp.WriteString(content)
			cerr := tmp.Close()
			if werr == nil && cerr == nil {
				if verr := s.runner.ValidateConfig(tmpName); verr != nil {
					_ = os.Remove(tmpName)
					return http.StatusBadRequest, verr
				}
			}
			_ = os.Remove(tmpName)
		}
	}
	if err := atomicWrite(s.runner.ConfigPath(id), []byte(content)); err != nil {
		return http.StatusInternalServerError, err
	}
	// 非 TOML 编辑格式：保存用户原文作为编辑器视图缓存（TOML 仍是唯一配置真源）
	if viewFormat != "" && viewFormat != string(config.FormatTOML) && viewRaw != "" {
		_ = s.store.SaveConfigView(id, strings.ToLower(viewFormat), viewRaw, tomlHash(content))
	} else {
		_ = s.store.DeleteConfigView(id)
	}
	// 更新元信息时间戳
	if inst, err := s.store.GetInstance(id); err == nil {
		_, _ = s.store.UpdateInstance(id, inst.Name, inst.GroupID, inst.Autostart)
	}
	return http.StatusOK, nil
}

// setLogLevel 在当前编辑格式下就地修改日志级别并保存，保持其余内容、注释与字段顺序不变。
func (s *Server) setLogLevel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	var req struct {
		Content string `json:"content"`
		Format  string `json:"format"`
		Level   string `json:"level"`
		Save    *bool  `json:"save"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	format := config.Format(strings.ToLower(strings.TrimSpace(req.Format)))
	if format == "" {
		format = config.FormatTOML
	}
	switch format {
	case config.FormatTOML, config.FormatYAML, config.FormatJSON, config.FormatINI:
	default:
		writeError(w, http.StatusBadRequest, "不支持的配置格式: "+string(format))
		return
	}
	updated, err := config.SetLogLevel(req.Content, format, req.Level)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tomlText := updated
	viewFormat, viewRaw := "", ""
	if format != config.FormatTOML {
		tomlText, err = config.ConvertTo(updated, format, config.FormatTOML)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		viewFormat, viewRaw = string(format), updated
	}
	level, _ := config.GetLogLevel(tomlText, config.FormatTOML)
	if req.Save != nil && !*req.Save {
		// 仅返回修改后的文本（不写入），供前端在存在未保存编辑时局部修改
		writeJSON(w, http.StatusOK, map[string]any{
			"config": tomlText,
			"raw":    updated,
			"format": string(format),
			"level":  level,
		})
		return
	}
	if status, err := s.saveConfigText(id, tomlText, viewFormat, viewRaw); err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config": tomlText,
		"raw":    updated,
		"format": string(format),
		"level":  level,
	})
}

func (s *Server) convertConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content  string `json:"content"`
		Format   string `json:"format"`
		To       string `json:"to"`
		Filename string `json:"filename"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	format := config.DetectFormat(req.Filename, req.Content)
	if req.Format != "" {
		format = config.Format(strings.ToLower(req.Format))
	}
	target := config.FormatTOML
	if req.To != "" {
		target = config.Format(strings.ToLower(req.To))
	}
	var out string
	var err error
	if req.To != "" {
		out, err = config.ConvertTo(req.Content, format, target)
	} else {
		out, err = config.Convert(req.Content, format)
	}
	if err != nil {
		line := 0
		if ce, ok := err.(*config.Error); ok {
			line = ce.Line
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "line": line})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"config": out, "format": string(target)})
}

func (s *Server) startInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err := s.runner.Start(id); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, runner.ErrAlreadyRunning) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.runner.State(id))
}

func (s *Server) stopInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.runner.Stop(id); err != nil {
		if errors.Is(err, runner.ErrNotRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.runner.State(id))
}

func (s *Server) restartInstance(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err := s.runner.Restart(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.runner.State(id))
}

// ---- 日志 ----

func logOptions(r *http.Request) logs.Options {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 500
	}
	return logs.Options{
		Level:   q.Get("level"),
		Keyword: q.Get("keyword"),
		Limit:   limit,
		File:    q.Get("file"),
	}
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	opt := logOptions(r)
	lines, size, err := s.logs.Read(id, opt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines, "size": size})
}

func (s *Server) listLogFiles(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	files, err := s.logs.Files(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) cleanLogs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	if err := s.logs.Clean(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) exportLogs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	opt := logOptions(r)
	opt.Limit = 0
	text, err := s.logs.Export(id, opt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := fmt.Sprintf("%s-logs-%s.txt", id, time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = io.WriteString(w, text)
}

// streamLogs 以 SSE 方式持续推送日志追加内容。
func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetInstance(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "实例不存在")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "不支持流式响应")
		return
	}
	file := r.URL.Query().Get("file")
	offsetStr := r.URL.Query().Get("offset")
	var offset int64
	if offsetStr != "" {
		offset, _ = strconv.ParseInt(offsetStr, 10, 64)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	// 若未指定偏移，从当前文件末尾开始推送增量
	if offsetStr == "" {
		_, offset, _ = s.logs.ReadFromOffset(id, file, 0)
	}
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			lines, newOffset, err := s.logs.ReadFromOffset(id, file, offset)
			if err != nil {
				continue
			}
			offset = newOffset
			if len(lines) > 0 {
				// 过滤级别/关键字由前端处理或查询参数处理
				for _, l := range lines {
					b, _ := json.Marshal(l)
					fmt.Fprintf(w, "data: %s\n\n", b)
				}
				flusher.Flush()
			}
			// 心跳
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// ---- 二进制 ----

func (s *Server) getBinary(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.bin.Info())
}

// ---- 设置 ----

func (s *Server) getSettings(w http.ResponseWriter, _ *http.Request) {
	st, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var req model.Settings
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	if err := s.store.SetSettings(req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if saved, err := s.store.GetSettings(); err == nil {
		s.logs.Configure(saved.LogMaxSizeMB, 5, saved.LogRetentionDays)
	}
	writeJSON(w, http.StatusOK, req)
}

// ---- 模板 ----

func (s *Server) getTemplate(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"config": defaultConfig})
}

// ---- 文件工具 ----

// atomicWrite 先写临时文件再重命名，保证配置写入原子性。
func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

var _ = sort.Strings
