package prober

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"backend/internal/config"

	"golang.org/x/net/proxy"
)

const (
	mihomoLatestReleaseAPI = "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"
	mihomoReleaseWebBase   = "https://github.com/MetaCubeX/mihomo"
)

var expandedAssetHrefRe = regexp.MustCompile(`href=["']([^"']*?/releases/download/[^"']+)["']`)

// DownloadMihomoOptions configures downloading mihomo into the app's bin/mihomo path.
type DownloadMihomoOptions struct {
	CustomURL      string `json:"custom_url"`
	MirrorPrefix   string `json:"mirror_prefix"`
	ProxyURL       string `json:"proxy_url"`
	DestPath       string `json:"-"`
	ReleaseAPI     string `json:"-"`
	ReleaseWebBase string `json:"-"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

// DownloadMihomo downloads the mihomo binary (from GitHub Releases or custom_url),
// extracts it if compressed, installs it to bin/mihomo, and verifies `mihomo -v`.
func (p *Prober) DownloadMihomo(ctx context.Context, opts DownloadMihomoOptions) (EngineStatus, error) {
	dest := strings.TrimSpace(opts.DestPath)
	if dest == "" {
		dest = config.AppMihomoBinPath()
	}

	customURL := strings.TrimSpace(opts.CustomURL)
	proxyRedacted := redactProxyURL(opts.ProxyURL)
	slog.Info("starting mihomo download",
		"os", runtime.GOOS,
		"arch", runtime.GOARCH,
		"dest", dest,
		"custom_url", customURL,
		"proxy", proxyRedacted,
	)

	if err := validateCustomDownloadURL(customURL); err != nil {
		slog.Error("mihomo download failed: invalid custom_url",
			"stage", "validate_custom_url",
			"custom_url", customURL,
			"proxy", proxyRedacted,
			"error", err,
		)
		return p.Status(), err
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		slog.Error("mihomo download failed: mkdir dest",
			"stage", "mkdir",
			"dest", dest,
			"error", err,
		)
		return p.Status(), fmt.Errorf("创建目标目录失败: %w", err)
	}

	releaseClient, err := buildDownloadHTTPClient(opts.ProxyURL, 20*time.Second)
	if err != nil {
		slog.Error("mihomo download failed: invalid proxy",
			"stage", "build_release_client",
			"proxy", proxyRedacted,
			"error", err,
		)
		return p.Status(), err
	}

	downloadURL := customURL
	mirror := strings.TrimSpace(opts.MirrorPrefix)
	if downloadURL == "" {
		assetURL, err := resolveMihomoAssetWithFallback(ctx, releaseClient, opts, runtime.GOOS, runtime.GOARCH, proxyRedacted)
		if err != nil {
			slog.Error("mihomo download failed: resolve release asset",
				"stage", "resolve_release",
				"os", runtime.GOOS,
				"arch", runtime.GOARCH,
				"proxy", proxyRedacted,
				"error", err,
			)
			return p.Status(), err
		}
		downloadURL = applyMirrorPrefix(assetURL, mirror)
	}

	slog.Info("resolved mihomo download url",
		"download_url", downloadURL,
		"proxy", proxyRedacted,
	)

	client, err := buildDownloadHTTPClient(opts.ProxyURL, 2*time.Minute)
	if err != nil {
		slog.Error("mihomo download failed: build download client",
			"stage", "build_download_client",
			"proxy", proxyRedacted,
			"error", err,
		)
		return p.Status(), err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		slog.Error("mihomo download failed: new request",
			"stage", "build_request",
			"download_url", downloadURL,
			"error", err,
		)
		return p.Status(), fmt.Errorf("构造下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "SubLoom-Prober-Installer")

	resp, err := client.Do(req)
	if err != nil {
		slog.Error("mihomo download failed: http request",
			"stage", "http_get",
			"download_url", downloadURL,
			"proxy", proxyRedacted,
			"error", err,
		)
		return p.Status(), fmt.Errorf("下载 mihomo 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Error("mihomo download failed: unexpected http status",
			"stage", "http_status",
			"download_url", downloadURL,
			"proxy", proxyRedacted,
			"status_code", resp.StatusCode,
		)
		return p.Status(), fmt.Errorf("下载 mihomo 返回异常状态码: HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024*1024))
	if err != nil {
		slog.Error("mihomo download failed: read body",
			"stage", "read_body",
			"download_url", downloadURL,
			"proxy", proxyRedacted,
			"error", err,
		)
		return p.Status(), fmt.Errorf("读取下载内容失败: %w", err)
	}

	binData, err := extractMihomoBinary(downloadURL, raw)
	if err != nil {
		slog.Error("mihomo download failed: extract binary",
			"stage", "extract",
			"download_url", downloadURL,
			"raw_bytes", len(raw),
			"error", err,
		)
		return p.Status(), err
	}

	tmpPath := dest + ".tmp"
	if err := os.WriteFile(tmpPath, binData, 0o755); err != nil {
		slog.Error("mihomo download failed: write binary",
			"stage", "write_tmp",
			"tmp_path", tmpPath,
			"error", err,
		)
		return p.Status(), fmt.Errorf("写入 mihomo 二进制失败: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		_ = os.Remove(tmpPath)
		slog.Error("mihomo download failed: chmod",
			"stage", "chmod",
			"tmp_path", tmpPath,
			"error", err,
		)
		return p.Status(), fmt.Errorf("设置执行权限失败: %w", err)
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		slog.Error("mihomo download failed: rename binary",
			"stage", "rename",
			"tmp_path", tmpPath,
			"dest", dest,
			"error", err,
		)
		return p.Status(), fmt.Errorf("安装 mihomo 到 %s 失败: %w", dest, err)
	}

	vCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(vCtx, dest, "-v").CombinedOutput(); err != nil {
		slog.Error("mihomo download failed: verify binary version",
			"stage", "verify_version",
			"dest", dest,
			"output", strings.TrimSpace(string(out)),
			"error", err,
		)
		return p.Status(), fmt.Errorf("已下载到 %s，但校验版本失败: %v (%s)", dest, err, strings.TrimSpace(string(out)))
	}

	st := p.RefreshStatus()
	slog.Info("mihomo download and verification succeeded",
		"dest", dest,
		"version", st.MihomoVersion,
		"available", st.MihomoAvailable,
	)
	return st, nil
}

func applyMirrorPrefix(rawURL, mirrorPrefix string) string {
	m := strings.TrimSpace(mirrorPrefix)
	if m == "" {
		return rawURL
	}
	if !strings.HasSuffix(m, "/") {
		m += "/"
	}
	return m + rawURL
}

func validateCustomDownloadURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return fmt.Errorf("自定义地址格式无效，请输入完整的 http:// 或 https:// 下载地址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("自定义地址协议 %q 不受支持，仅支持 http 或 https", u.Scheme)
	}
	if p := u.Port(); p != "" {
		portNum, err := strconv.Atoi(p)
		if err != nil || portNum < 1 || portNum > 65535 {
			return fmt.Errorf("自定义地址端口 %q 无效，需在 1-65535 之间", p)
		}
	}
	return nil
}

func redactProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "<invalid-proxy-url>"
	}
	if u.User != nil {
		if _, hasPwd := u.User.Password(); hasPwd {
			u.User = url.UserPassword("***", "***")
		} else {
			u.User = url.User("***")
		}
	}
	return u.String()
}

func buildDownloadHTTPClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return &http.Client{Timeout: timeout}, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("代理地址格式无效，请使用 http://、https:// 或 socks5:// 完整地址")
	}
	if p := u.Port(); p != "" {
		portNum, err := strconv.Atoi(p)
		if err != nil || portNum < 1 || portNum > 65535 {
			return nil, fmt.Errorf("代理端口 %q 无效，需在 1-65535 之间", p)
		}
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https":
		tr := &http.Transport{
			Proxy: http.ProxyURL(u),
		}
		return &http.Client{Timeout: timeout, Transport: tr}, nil
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u.User != nil {
			pwd, _ := u.User.Password()
			auth = &proxy.Auth{
				User:     u.User.Username(),
				Password: pwd,
			}
		}
		dialer, err := proxy.SOCKS5("tcp", u.Host, auth, proxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("初始化 SOCKS5 代理失败: %w", err)
		}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if cd, ok := dialer.(proxy.ContextDialer); ok {
					return cd.DialContext(ctx, network, addr)
				}
				return dialer.Dial(network, addr)
			},
		}
		return &http.Client{Timeout: timeout, Transport: tr}, nil
	default:
		return nil, fmt.Errorf("不支持的代理协议 %q，仅支持 http、https、socks5", u.Scheme)
	}
}

func resolveMihomoAssetWithFallback(ctx context.Context, client *http.Client, opts DownloadMihomoOptions, goos, goarch, proxyRedacted string) (string, error) {
	apiURL := strings.TrimSpace(opts.ReleaseAPI)
	if apiURL == "" {
		apiURL = mihomoLatestReleaseAPI
	}

	assetURL, apiErr := resolveLatestMihomoAssetURL(ctx, client, apiURL, goos, goarch)
	if apiErr == nil {
		return assetURL, nil
	}

	webBase := strings.TrimSpace(opts.ReleaseWebBase)
	if webBase == "" && strings.TrimSpace(opts.ReleaseAPI) == "" {
		webBase = mihomoReleaseWebBase
	}
	if webBase == "" {
		return "", apiErr
	}

	slog.Warn("github release api failed, falling back to web releases/latest",
		"api_url", apiURL,
		"web_base", webBase,
		"proxy", proxyRedacted,
		"api_error", apiErr,
	)

	webAssetURL, webErr := resolveLatestMihomoAssetURLFromWeb(ctx, client, webBase, goos, goarch)
	if webErr == nil {
		slog.Info("resolved mihomo release via web fallback",
			"web_base", webBase,
			"asset_url", webAssetURL,
		)
		return webAssetURL, nil
	}

	return "", fmt.Errorf("%v；网页降级解析也失败: %v（可更换代理节点或填写自定义下载地址）", apiErr, webErr)
}

func resolveLatestMihomoAssetURL(ctx context.Context, client *http.Client, apiURL, goos, goarch string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造 Release 请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "SubLoom-Prober-Installer")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("获取 mihomo Release 信息失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		snippet := strings.ToLower(string(snippetBytes))
		if resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode == http.StatusForbidden && strings.Contains(snippet, "rate limit")) ||
			strings.Contains(snippet, "api rate limit exceeded") {
			return "", fmt.Errorf("GitHub API 请求频率受限（HTTP %d，当前出口 IP 配额可能已耗尽）", resp.StatusCode)
		}
		return "", fmt.Errorf("获取 mihomo Release 失败: HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&rel); err != nil {
		return "", fmt.Errorf("解析 Release JSON 失败: %w", err)
	}

	return pickBestMihomoAsset(rel.Assets, goos, goarch)
}

func resolveLatestMihomoAssetURLFromWeb(ctx context.Context, client *http.Client, webBase, goos, goarch string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	base := strings.TrimRight(strings.TrimSpace(webBase), "/")
	latestURL := base + "/releases/latest"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造网页 Release 请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "SubLoom-Prober-Installer")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求网页最新版本失败: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("网页最新版本返回异常状态码: HTTP %d", resp.StatusCode)
	}

	finalPath := strings.TrimRight(resp.Request.URL.Path, "/")
	tag := path.Base(finalPath)
	if tag == "" || tag == "." || tag == "/" || strings.EqualFold(tag, "latest") {
		return "", fmt.Errorf("未能从网页跳转路径 %q 解析到最新版本号", finalPath)
	}

	expandedURL := fmt.Sprintf("%s/releases/expanded_assets/%s", base, url.PathEscape(tag))
	expReq, err := http.NewRequestWithContext(ctx, http.MethodGet, expandedURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造资产列表请求失败: %w", err)
	}
	expReq.Header.Set("User-Agent", "SubLoom-Prober-Installer")

	expResp, err := client.Do(expReq)
	if err != nil {
		return "", fmt.Errorf("获取版本 %s 资产列表失败: %w", tag, err)
	}
	defer expResp.Body.Close()

	if expResp.StatusCode < 200 || expResp.StatusCode >= 300 {
		return "", fmt.Errorf("获取版本 %s 资产列表返回异常状态码: HTTP %d", tag, expResp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(expResp.Body, 4*1024*1024))
	if err != nil {
		return "", fmt.Errorf("读取资产列表失败: %w", err)
	}

	parsedBase, err := url.Parse(base)
	if err != nil || parsedBase.Scheme == "" || parsedBase.Host == "" {
		return "", fmt.Errorf("无效的网页基础地址 %q", base)
	}

	matches := expandedAssetHrefRe.FindAllStringSubmatch(string(bodyBytes), -1)
	assets := make([]releaseAsset, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		href := strings.TrimSpace(m[1])
		ref, err := url.Parse(href)
		if err != nil {
			continue
		}
		absURL := parsedBase.ResolveReference(ref).String()
		name := path.Base(ref.Path)
		if name == "" || name == "." || name == "/" {
			continue
		}
		assets = append(assets, releaseAsset{
			Name:               name,
			BrowserDownloadURL: absURL,
		})
	}

	return pickBestMihomoAsset(assets, goos, goarch)
}

func pickBestMihomoAsset(assets []releaseAsset, goos, goarch string) (string, error) {
	prefix := fmt.Sprintf("mihomo-%s-%s-", goos, goarch)
	ext := ".gz"
	if goos == "windows" {
		ext = ".zip"
	}

	bestURL := ""
	bestScore := -1
	for _, a := range assets {
		name := strings.ToLower(a.Name)
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ext) {
			continue
		}
		if strings.Contains(name, "alpha") || strings.Contains(name, "go120") {
			continue
		}
		score := 10
		if strings.Contains(name, "compatible") {
			score = 20
		} else if !strings.Contains(name, "-v1-") && !strings.Contains(name, "-v2-") && !strings.Contains(name, "-v3-") {
			score = 30
		}
		if score > bestScore {
			bestScore = score
			bestURL = a.BrowserDownloadURL
		}
	}
	if bestURL == "" {
		return "", fmt.Errorf("未找到适配 %s/%s 的 mihomo Release 安装包", goos, goarch)
	}
	return bestURL, nil
}

func extractMihomoBinary(downloadURL string, raw []byte) ([]byte, error) {
	lowerURL := strings.ToLower(strings.Split(downloadURL, "?")[0])
	switch {
	case strings.HasSuffix(lowerURL, ".gz"):
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("解压 gzip 失败: %w", err)
		}
		defer gr.Close()
		out, err := io.ReadAll(io.LimitReader(gr, 128*1024*1024))
		if err != nil {
			return nil, fmt.Errorf("读取 gzip 内容失败: %w", err)
		}
		return out, nil
	case strings.HasSuffix(lowerURL, ".zip"):
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, fmt.Errorf("解压 zip 失败: %w", err)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			base := strings.ToLower(filepath.Base(f.Name))
			if strings.Contains(base, "mihomo") {
				rc, err := f.Open()
				if err != nil {
					return nil, fmt.Errorf("打开 zip 内文件失败: %w", err)
				}
				defer rc.Close()
				return io.ReadAll(io.LimitReader(rc, 128*1024*1024))
			}
		}
		return nil, fmt.Errorf("zip 压缩包中未找到 mihomo 可执行文件")
	default:
		return raw, nil
	}
}
