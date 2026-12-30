// Package binary 管理官方 frpc 二进制：检查更新、按 GOOS/GOARCH 下载、sha256 校验、原子替换。
package binary

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"frpc-panel/internal/runner"
)

const (
	repoOwner = "fatedier"
	repoName  = "frp"
)

// Info 描述当前二进制版本。
type Info struct {
	Path      string `json:"path"`
	Version   string `json:"version"`   // 例如 v0.73.0；未知时为空
	Installed bool   `json:"installed"`
	Size      int64  `json:"size"`
}

// UpdateInfo 描述检查更新结果。
type UpdateInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	AssetName       string `json:"assetName"`
	DownloadURL     string `json:"downloadUrl"`
	ChecksumURL     string `json:"checksumUrl"`
}

// Manager 管理二进制。
type Manager struct {
	dataDir string
	client  *http.Client
	apiBase string
	dlBase  string
}

// NewManager 创建二进制管理器。
func NewManager(dataDir string) *Manager {
	return &Manager{
		dataDir: dataDir,
		client:  &http.Client{Timeout: 5 * time.Minute},
		apiBase: "https://api.github.com",
		dlBase:  "https://github.com",
	}
}

// BinPath 返回当前平台的 frpc 二进制路径。
func (m *Manager) BinPath() string {
	return filepath.Join(m.dataDir, "frpc", runner.OSBinaryName())
}

// VersionFile 返回版本记录文件路径。
func (m *Manager) VersionFile() string {
	return filepath.Join(m.dataDir, "frpc", "version")
}

// Info 返回当前安装信息。
func (m *Manager) Info() Info {
	p := m.BinPath()
	info := Info{Path: p, Version: m.installedVersion()}
	if st, err := os.Stat(p); err == nil {
		info.Installed = true
		info.Size = st.Size()
	}
	return info
}

func (m *Manager) installedVersion() string {
	b, err := os.ReadFile(m.VersionFile())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// EnsureInstalled 如果二进制缺失则下载最新版本；若已存在则不联网。
func (m *Manager) EnsureInstalled(ctx context.Context) error {
	if _, err := os.Stat(m.BinPath()); err == nil {
		return nil
	}
	_, err := m.DownloadLatest(ctx)
	return err
}

type releaseResp struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

func (m *Manager) token() string {
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
}

// latestTagViaRedirect 通过 releases/latest 的 302 跳转解析最新 tag，避免 GitHub API 限流。
func (m *Manager) latestTagViaRedirect(ctx context.Context) (string, error) {
	url := fmt.Sprintf("%s/%s/%s/releases/latest", m.dlBase, repoOwner, repoName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "frpc-panel")
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("未找到最新 release（HTTP %d）", resp.StatusCode)
	}
	tag := loc[strings.LastIndex(loc, "/")+1:]
	if tag == "" || tag == "latest" {
		return "", errors.New("无法解析最新 release 版本号")
	}
	return tag, nil
}

func (m *Manager) fetchLatestRelease(ctx context.Context) (*releaseResp, error) {
	// 优先使用 API（可带 GITHUB_TOKEN 提高配额）
	url := fmt.Sprintf("%s/repos/%s/%s/releases/latest", m.apiBase, repoOwner, repoName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "frpc-panel")
	if t := m.token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := m.client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var r releaseResp
			if err := json.NewDecoder(resp.Body).Decode(&r); err == nil && r.TagName != "" {
				return &r, nil
			}
		}
	}
	// 回退：通过网页跳转解析最新 tag
	tag, terr := m.latestTagViaRedirect(ctx)
	if terr != nil {
		return nil, fmt.Errorf("获取最新 release 失败: %v", terr)
	}
	return &releaseResp{TagName: tag}, nil
}

// AssetName 返回当前平台对应的 release 资产名，例如 frp_0.73.0_windows_amd64.zip。
func AssetName(tag string) string {
	ver := strings.TrimPrefix(tag, "v")
	return fmt.Sprintf("frp_%s_%s_%s%s", ver, runtime.GOOS, runtime.GOARCH, archiveExt())
}

func archiveExt() string {
	if runtime.GOOS == "windows" {
		return ".zip"
	}
	return ".tar.gz"
}

// CheckUpdate 检查最新版本。
func (m *Manager) CheckUpdate(ctx context.Context) (UpdateInfo, error) {
	rel, err := m.fetchLatestRelease(ctx)
	if err != nil {
		return UpdateInfo{}, err
	}
	asset := AssetName(rel.TagName)
	info := UpdateInfo{
		CurrentVersion: m.installedVersion(),
		LatestVersion:  rel.TagName,
		UpdateAvailable: m.installedVersion() != rel.TagName || !m.Info().Installed,
		AssetName:      asset,
		ChecksumURL:    fmt.Sprintf("%s/%s/%s/releases/download/%s/frp_sha256_checksums.txt", m.dlBase, repoOwner, repoName, rel.TagName),
	}
	for _, a := range rel.Assets {
		if a.Name == asset {
			info.DownloadURL = a.BrowserDownloadURL
			break
		}
	}
	if info.DownloadURL == "" {
		// 通过 API 未拿到资产列表（例如回退到跳转解析）时，直接拼官方下载地址
		info.DownloadURL = fmt.Sprintf("%s/%s/%s/releases/download/%s/%s", m.dlBase, repoOwner, repoName, rel.TagName, asset)
	}
	return info, nil
}

// DownloadLatest 下载并安装最新版本，返回新版本信息。
func (m *Manager) DownloadLatest(ctx context.Context) (UpdateInfo, error) {
	info, err := m.CheckUpdate(ctx)
	if err != nil {
		return info, err
	}
	if !info.UpdateAvailable {
		return info, nil
	}
	if err := m.Install(ctx, info); err != nil {
		return info, err
	}
	return info, nil
}

// Install 下载指定资产，校验 sha256 后原子替换二进制。
func (m *Manager) Install(ctx context.Context, info UpdateInfo) error {
	if info.DownloadURL == "" {
		return errors.New("缺少下载地址")
	}
	// 1. 校验和
	wantHash, err := m.fetchChecksum(ctx, info.ChecksumURL, info.AssetName)
	if err != nil {
		return err
	}
	// 2. 下载到临时目录
	dir := filepath.Join(m.dataDir, "frpc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpArchive := filepath.Join(dir, ".download-"+info.AssetName)
	if err := m.downloadFile(ctx, info.DownloadURL, tmpArchive); err != nil {
		return err
	}
	defer os.Remove(tmpArchive)

	gotHash, err := fileSHA256(tmpArchive)
	if err != nil {
		return err
	}
	if !strings.EqualFold(gotHash, wantHash) {
		return fmt.Errorf("sha256 校验失败：期望 %s，实际 %s", wantHash, gotHash)
	}
	// 3. 解压出 frpc
	tmpBin := filepath.Join(dir, ".frpc-new-"+runner.OSBinaryName())
	_ = os.Remove(tmpBin)
	if err := extractBinary(tmpArchive, runner.OSBinaryName(), tmpBin); err != nil {
		return err
	}
	defer os.Remove(tmpBin)
	_ = os.Chmod(tmpBin, 0o755)

	// 4. 原子替换
	target := m.BinPath()
	if err := os.Rename(tmpBin, target); err != nil {
		// Windows 下目标被占用（进程运行中）时重试；调用方应确保已停止实例
		return fmt.Errorf("替换二进制失败: %w", err)
	}
	if info.LatestVersion != "" {
		_ = os.WriteFile(m.VersionFile(), []byte(info.LatestVersion+"\n"), 0o644)
	}
	return nil
}

func (m *Manager) fetchChecksum(ctx context.Context, url, asset string) (string, error) {
	if url == "" {
		return "", errors.New("缺少校验和地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "frpc-panel")
	resp, err := m.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载校验和失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载校验和返回 %d", resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[1] == asset {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("校验和文件中没有 %s", asset)
}

func (m *Manager) downloadFile(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "frpc-panel")
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载返回 %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		return err
	}
	return f.Sync()
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractBinary(archive, binName, dst string) error {
	if strings.HasSuffix(archive, ".zip") {
		return extractZip(archive, binName, dst)
	}
	return extractTarGz(archive, binName, dst)
}

func extractZip(archive, binName, dst string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if filepath.Base(f.Name) == binName && !strings.HasSuffix(f.Name, "/") {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			return copyToFile(rc, dst)
		}
	}
	return fmt.Errorf("压缩包中没有 %s", binName)
}

func extractTarGz(archive, binName, dst string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binName {
			return copyToFile(tr, dst)
		}
	}
	return fmt.Errorf("压缩包中没有 %s", binName)
}

func copyToFile(r io.Reader, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	if _, err := io.CopyBuffer(f, r, buf); err != nil {
		return err
	}
	return f.Sync()
}
