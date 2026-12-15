package skills

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

// setupDir 把全局数据根指到临时目录，返回 skills 标准目录。
func setupDir(t *testing.T) string {
	t.Helper()
	paths.SetDataDir(t.TempDir())
	t.Cleanup(func() { paths.SetDataDir("") })
	return Dir()
}

func writeSkill(t *testing.T, dir, name, frontmatter, body string) string {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\n" + frontmatter + "\n---\n\n" + body
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return skillDir
}

func TestInstallFromPathDirAndList(t *testing.T) {
	root := setupDir(t)
	src := t.TempDir()
	writeSkill(t, src, "demo", `name: demo-skill
description: "演示技能"`, "# demo")
	writeSkill(t, src, "second", `name: second
description: 第二个`, "# second")

	installed, err := InstallFromPath(src)
	if err != nil {
		t.Fatalf("InstallFromPath: %v", err)
	}
	if len(installed) != 2 {
		t.Fatalf("want 2 skills, got %d", len(installed))
	}
	// 安装到标准目录，名称取 frontmatter name（非源目录名）。
	if _, err := os.Stat(filepath.Join(root, "demo-skill", "SKILL.md")); err != nil {
		t.Fatalf("demo-skill not installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "second", "SKILL.md")); err != nil {
		t.Fatalf("second not installed: %v", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 listed, got %d", len(list))
	}
	if list[0].Name != "demo-skill" || list[1].Name != "second" {
		t.Fatalf("list not sorted by name: %+v", list)
	}
	if list[0].Description != "演示技能" {
		t.Fatalf("frontmatter description not parsed: %q", list[0].Description)
	}
	if list[0].Entry != "SKILL.md" {
		t.Fatalf("entry = %q", list[0].Entry)
	}
	if !strings.HasSuffix(list[0].Path, filepath.Join("skills", "demo-skill")) {
		t.Fatalf("path = %q", list[0].Path)
	}
}

func TestInstallFromBytesZipBundle(t *testing.T) {
	root := setupDir(t)
	src := t.TempDir()
	writeSkill(t, src, "fnos", `name: fnos-cli
description: 管理 fnOS 设备`, "# fnos")
	// 模拟 bundle：技能内还有 entries/、reference/ 子目录，不应被当成新技能。
	sub := filepath.Join(src, "fnos", "entries")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "trim.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	data := zipBytes(t, map[string]string{
		"fnos/SKILL.md":          "---\nname: fnos-cli\ndescription: 管理 fnOS 设备\n---\n\n# fnos\n",
		"fnos/entries/trim.md":   "x",
		"fnos/reference/_index.md": "y",
	})
	installed, err := InstallFromBytes(data)
	if err != nil {
		t.Fatalf("InstallFromBytes: %v", err)
	}
	if len(installed) != 1 {
		t.Fatalf("want 1 skill, got %d: %+v", len(installed), installed)
	}
	if installed[0].Name != "fnos-cli" {
		t.Fatalf("name = %q", installed[0].Name)
	}
	if _, err := os.Stat(filepath.Join(root, "fnos-cli", "entries", "trim.md")); err != nil {
		t.Fatalf("bundle assets not copied: %v", err)
	}
}

func TestInstallFromBytesRejectsZipSlip(t *testing.T) {
	setupDir(t)
	data := zipBytes(t, map[string]string{
		"../evil/SKILL.md": "---\nname: evil\n---\n",
	})
	if _, err := InstallFromBytes(data); err == nil {
		t.Fatal("zip-slip must be rejected")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(Dir()), "evil")); !os.IsNotExist(err) {
		t.Fatal("zip-slip escaped the extraction dir")
	}
}

func TestInstallRejectsNonSkillSource(t *testing.T) {
	setupDir(t)
	empty := t.TempDir()
	if _, err := InstallFromPath(empty); err == nil || !strings.Contains(err.Error(), "未发现技能") {
		t.Fatalf("want 未发现技能 error, got %v", err)
	}
	if _, err := InstallFromBytes([]byte("not a zip")); err == nil {
		t.Fatal("non-zip bytes must be rejected")
	}
}

func TestDelete(t *testing.T) {
	root := setupDir(t)
	writeSkill(t, root, "gone", `name: gone`, "# g")
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
	if err := Delete("gone"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "gone")); !os.IsNotExist(err) {
		t.Fatal("skill dir still exists after Delete")
	}
	if err := Delete("gone"); err == nil {
		t.Fatal("deleting missing skill must error")
	}
	// 路径穿越名称必须拒绝。
	for _, bad := range []string{"..", "a/b", ".hidden", ""} {
		if err := Delete(bad); err == nil {
			t.Fatalf("Delete(%q) must be rejected", bad)
		}
	}
}

func TestManifestEntryFallback(t *testing.T) {
	root := setupDir(t)
	dir := filepath.Join(root, "legacy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 无 SKILL.md，manifest 指定入口。
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(
		`{"name":"legacy-tool","version":"1.2.3","description":"旧式技能","entry":"doc.md"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte("# doc"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("want 1, got %d", len(list))
	}
	sk := list[0]
	if sk.Name != "legacy-tool" || sk.Version != "1.2.3" || sk.Entry != "doc.md" {
		t.Fatalf("unexpected skill: %+v", sk)
	}
}

func TestDiscoverDepthLimit(t *testing.T) {
	setupDir(t)
	src := t.TempDir()
	deep := filepath.Join(src, "a", "b", "c", "too-deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "SKILL.md"), []byte("---\nname: deep\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := InstallFromPath(src)
	if err == nil {
		t.Fatalf("depth-limited source must not install anything: %+v", list)
	}
	if len(list) != 0 {
		t.Fatalf("skill beyond depth limit must not install: %+v", list)
	}
}

// zipBytes 把 path→content 映射打包成 zip 字节流。
func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
