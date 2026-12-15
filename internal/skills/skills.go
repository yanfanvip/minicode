// Package skills 管理全局技能（Skill）目录 <data-dir>/skills。
//
// 一个目录是「技能」当且仅当它含 SKILL.md（frontmatter 提供
// name/description）或含带 entry 字段且入口文件存在的 manifest.json。
// 安装来源支持：本地目录、本地 zip、上传的 zip、网络 zip URL。
// 安装时把技能目录整体拷入标准目录（以技能名命名），同名覆盖。
package skills

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const (
	// MaxCompressedBytes 限制 zip/下载源的压缩体大小（50 MiB）。
	MaxCompressedBytes = 50 << 20
	// MaxExtractedBytes 限制解压后的总大小（200 MiB）。
	MaxExtractedBytes = 200 << 20
	// MaxFiles 限制单个包内的文件数。
	MaxFiles = 10000
	// maxDiscoverDepth 限制技能发现时向下扫描的目录深度（技能名在根下
	// 第 1~3 层；再深视为辅助文件目录）。
	maxDiscoverDepth = 3
	// downloadTimeout 限制网络安装的总耗时。
	downloadTimeout = 120 * time.Second
)

// Dir 返回技能安装标准目录 <data-dir>/skills。
func Dir() string {
	return filepath.Join(paths.GlobalRoot(), "skills")
}

// Skill 描述一个已发现的技能。
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path"`  // 技能目录绝对路径
	Entry       string `json:"entry"` // 入口文件，相对 Path（如 SKILL.md）
}

// EntryPath 返回入口文件的绝对路径。
func (s Skill) EntryPath() string {
	return filepath.Join(s.Path, s.Entry)
}

// List 扫描标准目录，返回按名称排序的技能列表（不含扫描错误）。
func List() ([]Skill, error) {
	return discover(Dir(), false)
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Delete 按名称删除技能目录。name 必须是标准目录下的直接子目录名。
func Delete(name string) error {
	if !nameRe.MatchString(name) || strings.Contains(name, string(filepath.Separator)) {
		return fmt.Errorf("非法技能名 %q", name)
	}
	target := filepath.Join(Dir(), name)
	if !under(Dir(), target) {
		return fmt.Errorf("非法技能路径 %q", target)
	}
	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("技能 %q 不存在", name)
		}
		return err
	}
	return os.RemoveAll(target)
}

// InstallFromPath 从本地路径安装：目录直接发现技能，文件按 zip 解析。
// 返回实际安装的技能列表。
func InstallFromPath(src string) ([]Skill, error) {
	abs, err := filepath.Abs(src)
	if err != nil {
		return nil, fmt.Errorf("解析路径 %q: %w", src, err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %q: %w", abs, err)
	}
	if st.IsDir() {
		list, err := discover(abs, true)
		if err != nil {
			return nil, err
		}
		return placeAll(list)
	}
	if st.Size() > MaxCompressedBytes {
		return nil, fmt.Errorf("文件过大（超过 %d MiB）", MaxCompressedBytes>>20)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %q: %w", abs, err)
	}
	return InstallFromBytes(data)
}

// InstallFromURL 从网络下载 zip 并安装（仅 http/https）。
func InstallFromURL(ctx context.Context, rawURL string) ([]Skill, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("仅支持 http/https 网络地址")
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, MaxCompressedBytes)
	if err != nil {
		return nil, fmt.Errorf("下载失败: %w", err)
	}
	return InstallFromBytes(data)
}

// InstallFromBytes 从 zip 字节流安装（上传的 zip）。
func InstallFromBytes(data []byte) ([]Skill, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("不是有效的 zip 文件: %w", err)
	}
	tmp, err := os.MkdirTemp("", "minicode-skill-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if err := extractZip(zr, tmp); err != nil {
		return nil, err
	}
	list, err := discover(tmp, true)
	if err != nil {
		return nil, err
	}
	return placeAll(list)
}

// placeAll 把发现的技能逐一拷入标准目录，返回安装后的技能。
func placeAll(list []Skill) ([]Skill, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("未发现技能：源中没有包含 SKILL.md 或有效 manifest.json 的目录")
	}
	installed := make([]Skill, 0, len(list))
	var errs []string
	for _, sk := range list {
		name := sanitizeName(sk.Name)
		if name == "" {
			name = sanitizeName(filepath.Base(sk.Path))
		}
		if name == "" {
			errs = append(errs, fmt.Sprintf("技能 %q 缺少合法名称", filepath.Base(sk.Path)))
			continue
		}
		dst := filepath.Join(Dir(), name)
		if !under(Dir(), dst) {
			errs = append(errs, fmt.Sprintf("技能 %q 目标路径非法", name))
			continue
		}
		if err := os.RemoveAll(dst); err != nil {
			errs = append(errs, fmt.Sprintf("覆盖 %q 失败: %v", name, err))
			continue
		}
		if err := copyDir(sk.Path, dst); err != nil {
			errs = append(errs, fmt.Sprintf("安装 %q 失败: %v", name, err))
			continue
		}
		sk.Name = name
		sk.Path = dst
		installed = append(installed, sk)
	}
	if len(installed) == 0 {
		return nil, fmt.Errorf("安装失败: %s", strings.Join(errs, "；"))
	}
	sort.Slice(installed, func(i, j int) bool { return installed[i].Name < installed[j].Name })
	return installed, nil
}

// discover 从 root 向下扫描（depth ≤ maxDiscoverDepth）收集技能目录。
// includeRoot=true 时先检查 root 自身是否为技能目录。
func discover(root string, includeRoot bool) ([]Skill, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("读取 %q: %w", root, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%q 不是目录", root)
	}
	var out []Skill
	if includeRoot {
		if sk, ok := readSkill(root); ok {
			return []Skill{sk}, nil
		}
	}
	type item struct {
		dir   string
		depth int
	}
	queue := []item{{dir: root, depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			sub := filepath.Join(cur.dir, e.Name())
			if sk, ok := readSkill(sub); ok {
				out = append(out, sk)
				continue // 技能目录内不再下钻（内部子目录是技能资产）
			}
			if cur.depth+1 < maxDiscoverDepth {
				queue = append(queue, item{dir: sub, depth: cur.depth + 1})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// readSkill 判断 dir 是否为技能目录并读取元数据。
func readSkill(dir string) (Skill, bool) {
	sk := Skill{Path: dir, Entry: "SKILL.md"}
	hasManifest := false
	var manifest struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Entry       string `json:"entry"`
	}
	if data, err := readFileHead(filepath.Join(dir, "manifest.json"), 64<<10); err == nil {
		if json.Unmarshal(data, &manifest) == nil {
			hasManifest = true
		}
	}
	entryPath := filepath.Join(dir, "SKILL.md")
	if fm, ok := readFrontmatter(entryPath); ok {
		sk.Name = strings.TrimSpace(fm["name"])
		sk.Description = strings.TrimSpace(fm["description"])
	} else if hasManifest && manifest.Entry != "" {
		// 无 SKILL.md 但 manifest 声明了其他入口文件。
		ep := filepath.Join(dir, filepath.FromSlash(manifest.Entry))
		if st, err := os.Stat(ep); err != nil || st.IsDir() {
			return Skill{}, false
		}
		sk.Entry = filepath.ToSlash(manifest.Entry)
		entryPath = ep
	} else {
		return Skill{}, false
	}
	if st, err := os.Stat(entryPath); err != nil || st.IsDir() {
		return Skill{}, false
	}
	if sk.Name == "" && hasManifest {
		sk.Name = strings.TrimSpace(manifest.Name)
	}
	if sk.Name == "" {
		sk.Name = filepath.Base(dir)
	}
	if sk.Description == "" && hasManifest {
		sk.Description = strings.TrimSpace(manifest.Description)
	}
	if hasManifest {
		sk.Version = strings.TrimSpace(manifest.Version)
	}
	return sk, true
}

// readFrontmatter 解析 markdown 文件头部 YAML frontmatter（仅 key: value 行）。
func readFrontmatter(path string) (map[string]string, bool) {
	data, err := readFileHead(path, 16<<10)
	if err != nil {
		return nil, false
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, false
	}
	out := map[string]string{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			return out, true
		}
		key, val, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		out[key] = val
	}
	return nil, false
}

// readFileHead 读取文件前 n 字节（文件更小时读全部）。
func readFileHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(n)))
}

// sanitizeName 把名称收敛为安全的目录名（非法字符剔除），失败返回空串。
func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	s := strings.Trim(b.String(), "._-")
	if s == "." || s == ".." || s == "" {
		return ""
	}
	return s
}

// extractZip 安全解压 zip 到 dst（防 zip-slip、拒 symlink、限总量/文件数）。
func extractZip(zr *zip.Reader, dst string) error {
	var total int64
	files := 0
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if name == "" || strings.ContainsRune(name, 0) {
			return fmt.Errorf("zip 内含非法路径")
		}
		target := filepath.Join(dst, name)
		if !under(dst, target) && target != filepath.Clean(dst) {
			return fmt.Errorf("zip 内含越界路径 %q", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue // 拒绝符号链接，避免安装后指向任意位置
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		files++
		if files > MaxFiles {
			return fmt.Errorf("zip 内文件过多（超过 %d）", MaxFiles)
		}
		if f.UncompressedSize64 > MaxExtractedBytes || total+int64(f.UncompressedSize64) > MaxExtractedBytes {
			return fmt.Errorf("解压体积过大（超过 %d MiB）", MaxExtractedBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		out.Close()
		rc.Close()
		total += n
		if copyErr != nil {
			return copyErr
		}
		if total > MaxExtractedBytes {
			return fmt.Errorf("解压体积过大（超过 %d MiB）", MaxExtractedBytes>>20)
		}
	}
	return nil
}

// copyDir 递归拷贝目录（跳过符号链接与 .git）。
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		if d.Name() == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func readLimited(r io.Reader, n int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > n {
		return nil, fmt.Errorf("内容过大（超过 %d MiB）", n>>20)
	}
	return data, nil
}

func under(dir, path string) bool {
	dir = filepath.Clean(dir)
	path = filepath.Clean(path)
	if path == dir {
		return true
	}
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}
