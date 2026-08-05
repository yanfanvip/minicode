// Package clangbackend indexes C and C++ using clang's semantic AST.
//
// clang is invoked as a subprocess emitting JSON, deliberately rather than linking
// libclang: libclang would require CGo, and keeping this binary CGo-free is what
// makes it trivial to build and ship. gcc has no equivalent - its dump flags target
// compiler developers and are not a stable format - so clang specifically is the
// requirement, even where it is installed under the name gcc.
//
// Two properties of C and C++ shape everything here. Parsing depends on flags:
// include paths, defines and language standard change what the code even means, so
// a compilation database is used when present. And a header is re-parsed by every
// translation unit that includes it, so declarations are deduplicated by position
// rather than trusted to appear once.
package clangbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

const (
	perFileTimeout = 25 * time.Second
	totalTimeout   = 5 * time.Minute
	// maxFiles bounds a run. A JSON AST dump is enormous - a two-line file expands
	// to every implicit builtin - so this trades completeness for finishing.
	maxFiles = 400
	// maxDumpBytes caps one translation unit's dump.
	maxDumpBytes = 64 << 20
)

var sourceExts = map[string]struct{}{
	".c": {}, ".cc": {}, ".cpp": {}, ".cxx": {}, ".c++": {}, ".m": {}, ".mm": {},
}

// Available reports whether clang and C/C++ sources are both present.
func Available(dir string) backend.Availability {
	if findClang() == "" {
		return backend.Availability{
			Reason: "未找到 clang/clang++（gcc 没有稳定的语义 AST 输出，无法替代）",
		}
	}
	if len(collectSources(dir)) == 0 {
		return backend.Availability{Reason: "未找到 C/C++ 源文件"}
	}
	return backend.Availability{OK: true}
}

func findClang() string {
	for _, name := range []string{"clang++", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func collectSources(dir string) []string {
	var out []string
	skip := map[string]struct{}{
		"node_modules": {}, ".git": {}, "build": {}, "dist": {}, "out": {},
		"cmake-build-debug": {}, "cmake-build-release": {}, ".minicode": {},
		"third_party": {}, "vendor": {},
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(out) >= maxFiles {
			return nil
		}
		if d.IsDir() {
			if _, bad := skip[d.Name()]; bad {
				return filepath.SkipDir
			}
			if strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := sourceExts[strings.ToLower(filepath.Ext(p))]; ok {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// compileCommand is one entry of a compile_commands.json database.
type compileCommand struct {
	Directory string   `json:"directory"`
	File      string   `json:"file"`
	Arguments []string `json:"arguments"`
	Command   string   `json:"command"`
}

// loadCompileDB reads a compilation database if the project has one. Without it,
// analysis falls back to default flags, which is enough for self-contained files
// and wrong for anything depending on include paths or defines.
func loadCompileDB(dir string) map[string][]string {
	var path string
	for _, candidate := range []string{
		filepath.Join(dir, "compile_commands.json"),
		filepath.Join(dir, "build", "compile_commands.json"),
	} {
		if _, err := os.Stat(candidate); err == nil {
			path = candidate
			break
		}
	}
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entries []compileCommand
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil
	}
	out := map[string][]string{}
	for _, e := range entries {
		args := e.Arguments
		if len(args) == 0 && e.Command != "" {
			args = strings.Fields(e.Command)
		}
		if len(args) == 0 {
			continue
		}
		out[normalise(e.File)] = filterFlags(args)
	}
	return out
}

// filterFlags keeps only what affects interpretation, dropping output and
// compilation-driving flags that conflict with a syntax-only run.
func filterFlags(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o", a == "-MF", a == "-MT", a == "-MQ":
			i++ // skip the flag and its value
		case a == "-c", a == "-MD", a == "-MMD", a == "-MP":
		case strings.HasPrefix(a, "-o"):
		case i == 0:
			// The compiler binary itself.
		case strings.HasPrefix(a, "-I"), strings.HasPrefix(a, "-D"),
			strings.HasPrefix(a, "-std"), strings.HasPrefix(a, "-isystem"),
			strings.HasPrefix(a, "-include"), strings.HasPrefix(a, "-f"),
			strings.HasPrefix(a, "-W"), strings.HasPrefix(a, "-U"):
			out = append(out, a)
		}
	}
	return out
}

func normalise(p string) string {
	return filepath.ToSlash(filepath.Clean(p))
}

// astNode is the subset of clang's JSON dump this backend reads. The format is
// aimed at tooling and debugging rather than being a committed stable API, so only
// long-standing fields are relied on and anything unrecognised is skipped.
type astNode struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	Loc      *astLoc    `json:"loc"`
	Type     *astType   `json:"type"`
	Inner    []astNode  `json:"inner"`
	RefDecl  *astNode   `json:"referencedDecl"`
	MemberID string     `json:"referencedMemberDecl"`
	Parent   string     `json:"parentDeclContextId"`
	IsUsed   bool       `json:"isUsed"`
	Range    *astRanged `json:"range"`
}

type astLoc struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type astType struct {
	QualType string `json:"qualType"`
}

type astRanged struct {
	Begin *astLoc `json:"begin"`
	End   *astLoc `json:"end"`
}

// Index analyses every source file it can and merges the per-file results.
func Index(ctx context.Context, dir string) (*backend.Result, error) {
	clang := findClang()
	if clang == "" {
		return nil, fmt.Errorf("未找到 clang")
	}
	sources := collectSources(dir)
	if len(sources) == 0 {
		return nil, fmt.Errorf("未找到 C/C++ 源文件")
	}
	db := loadCompileDB(dir)

	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()

	res := &backend.Result{Language: "cpp"}
	if db == nil {
		res.Degraded = true
		res.Errors = append(res.Errors,
			"未找到 compile_commands.json：使用默认编译参数，依赖 include 路径或宏定义的文件可能解析不完整")
	}

	symKeys := map[string]struct{}{}
	refKeys := map[string]struct{}{}
	files := map[string]struct{}{}

	for _, src := range sources {
		if ctx.Err() != nil {
			res.Degraded = true
			res.Errors = append(res.Errors, "分析超时，覆盖不完整")
			break
		}
		if err := indexFile(ctx, clang, dir, src, db, res, symKeys, refKeys, files); err != nil {
			res.Degraded = true
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, err.Error())
			}
		}
	}

	for f := range files {
		res.Files = append(res.Files, f)
	}
	sort.Strings(res.Files)
	return res, nil
}

func indexFile(ctx context.Context, clang, root, src string, db map[string][]string,
	res *backend.Result, symKeys, refKeys, files map[string]struct{}) error {

	args := []string{"-Xclang", "-ast-dump=json", "-fsyntax-only"}
	if flags, ok := db[normalise(src)]; ok {
		args = append(args, flags...)
	}
	args = append(args, src)

	fileCtx, cancel := context.WithTimeout(ctx, perFileTimeout)
	defer cancel()

	cmd := exec.CommandContext(fileCtx, clang, args...)
	cmd.Dir = root
	var stdout bytes.Buffer
	stdout.Grow(1 << 20)
	cmd.Stdout = &stdout
	cmd.Stderr = nil

	// A file that does not compile still yields a usable partial AST, so the exit
	// status is not treated as fatal; only an unusable dump is.
	_ = cmd.Run()
	if stdout.Len() == 0 {
		return fmt.Errorf("%s: clang 未产出 AST", relTo(root, src))
	}
	if stdout.Len() > maxDumpBytes {
		return fmt.Errorf("%s: AST 输出过大（%d 字节），已跳过", relTo(root, src), stdout.Len())
	}

	var root0 astNode
	if err := json.Unmarshal(stdout.Bytes(), &root0); err != nil {
		return fmt.Errorf("%s: 解析 AST JSON 失败", relTo(root, src))
	}
	declCtx := &walkCtx{root: root}
	refCtx := &walkCtx{root: root}

	// Declaration identity within this translation unit, so a reference can name
	// what it points at. Ids are addresses valid only for this invocation, which is
	// why they are resolved here and never stored.
	declByID := map[string]declInfo{}
	collectDecls(&root0, declCtx, "", false, declByID)

	for id, d := range declByID {
		_ = id
		if d.file == "" || d.name == "" {
			continue
		}
		key := d.pkg + "|" + d.name + "|" + d.file + "|" + itoa(d.line)
		if _, dup := symKeys[key]; dup {
			continue
		}
		symKeys[key] = struct{}{}
		files[d.file] = struct{}{}
		res.Symbols = append(res.Symbols, backend.Symbol{
			Package:  d.pkg,
			Name:     d.name,
			Kind:     d.kind,
			FilePath: d.file,
			Line:     d.line,
			TypeRef:  d.typeRef,
			Exported: !strings.HasPrefix(lastSegment(d.name), "_"),
		})
	}

	collectRefs(&root0, refCtx, "", declByID, res, refKeys)
	return nil
}

type declInfo struct {
	pkg, name, kind, file, typeRef string
	line                           int
}

// walkCtx carries the last location clang actually printed. The JSON dump omits
// file and line whenever they repeat, so a node with an empty loc means "same as
// the previous node" - not "unknown". Treating it as unknown dropped everything
// after the first declaration in each file.
type walkCtx struct {
	root string
	file string
	line int
}

// resolve fills in a node's position from the running context.
func (w *walkCtx) resolve(n *astNode) (string, int, bool) {
	for _, loc := range []*astLoc{n.Loc, beginOf(n.Range)} {
		if loc == nil {
			continue
		}
		if loc.File != "" {
			rel := relTo(w.root, loc.File)
			if rel == "" || strings.HasPrefix(rel, "..") {
				// Inside a system or dependency header: remember it so following
				// nodes are not mistaken for project code.
				w.file = ""
				w.line = 0
				return "", 0, false
			}
			w.file = rel
		}
		if loc.Line > 0 {
			w.line = loc.Line
		}
		break
	}
	if w.file == "" || w.line == 0 {
		return "", 0, false
	}
	return w.file, w.line, true
}

func beginOf(r *astRanged) *astLoc {
	if r == nil {
		return nil
	}
	return r.Begin
}

// collectDecls records declarations, qualifying members by their owning record so
// the shape matches what every other backend stores.
func collectDecls(n *astNode, ctx *walkCtx, owner string, inFunc bool, out map[string]declInfo) {
	if n == nil {
		return
	}
	nextOwner := owner
	nextInFunc := inFunc
	switch n.Kind {
	case "CXXRecordDecl", "RecordDecl", "ClassTemplateDecl":
		if n.Name != "" {
			if file, line, ok := ctx.resolve(n); ok {
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: n.Name, kind: "type", file: file, line: line,
				}
			}
			nextOwner = n.Name
		}
	case "FunctionDecl":
		nextInFunc = true
		if n.Name != "" {
			if file, line, ok := ctx.resolve(n); ok {
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: n.Name, kind: "function",
					file: file, line: line, typeRef: namedType(n),
				}
			}
		}
	case "CXXMethodDecl", "CXXConstructorDecl":
		nextInFunc = true
		if n.Name != "" {
			if file, line, ok := ctx.resolve(n); ok {
				name := n.Name
				if owner != "" {
					name = owner + "." + n.Name
				}
				kind := "method"
				if n.Kind == "CXXConstructorDecl" {
					kind = "constructor"
				}
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: name, kind: kind,
					file: file, line: line, typeRef: namedType(n),
				}
			}
		}
	case "FieldDecl":
		if n.Name != "" {
			if file, line, ok := ctx.resolve(n); ok {
				name := n.Name
				if owner != "" {
					name = owner + "." + n.Name
				}
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: name, kind: "variable",
					file: file, line: line, typeRef: namedType(n),
				}
			}
		}
	case "VarDecl":
		// A variable inside a function body is a local, not a workspace symbol -
		// the same rule every other backend applies.
		if n.Name != "" && owner == "" && !inFunc {
			if file, line, ok := ctx.resolve(n); ok {
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: n.Name, kind: "variable",
					file: file, line: line, typeRef: namedType(n),
				}
			}
		}
	case "EnumDecl":
		if n.Name != "" {
			if file, line, ok := ctx.resolve(n); ok {
				out[n.ID] = declInfo{
					pkg: packageOf(file), name: n.Name, kind: "enum", file: file, line: line,
				}
			}
		}
	}
	for i := range n.Inner {
		collectDecls(&n.Inner[i], ctx, nextOwner, nextInFunc, out)
	}
}

// collectRefs records resolved references. clang already did the resolution; the
// only work here is attributing each one to the declaration it sits inside.
func collectRefs(n *astNode, ctx *walkCtx, enclosing string, decls map[string]declInfo,
	res *backend.Result, refKeys map[string]struct{}) {

	if n == nil {
		return
	}
	next := enclosing
	switch n.Kind {
	case "FunctionDecl", "CXXMethodDecl", "CXXConstructorDecl", "VarDecl":
		if d, ok := decls[n.ID]; ok {
			next = d.name
		}
	case "DeclRefExpr", "MemberExpr":
		targetID := n.MemberID
		if targetID == "" && n.RefDecl != nil {
			targetID = n.RefDecl.ID
		}
		if targetID != "" && enclosing != "" {
			if d, ok := decls[targetID]; ok && d.name != enclosing {
				file, line, ok2 := ctx.resolve(n)
				if !ok2 {
					file, line = d.file, d.line
				}
				key := file + "|" + itoa(line) + "|" + enclosing + "|" + d.name
				if _, dup := refKeys[key]; !dup {
					refKeys[key] = struct{}{}
					res.References = append(res.References, backend.Reference{
						FromPackage: packageOf(file),
						FromSymbol:  enclosing,
						ToPackage:   d.pkg,
						ToSymbol:    d.name,
						FilePath:    file,
						Line:        line,
						// Whether this is an invocation is decided by the parent
						// CallExpr, which the flat walk here does not track; a
						// member or function reference is recorded as a use, and the
						// call-vs-use split for C++ stays a known gap rather than a
						// guess.
						IsCall: d.kind == "function" || d.kind == "method",
					})
				}
			}
		}
	}
	for i := range n.Inner {
		collectRefs(&n.Inner[i], ctx, next, decls, res, refKeys)
	}
}

func namedType(n *astNode) string {
	if n.Type == nil {
		return ""
	}
	q := n.Type.QualType
	q = strings.TrimSuffix(q, " *")
	q = strings.TrimPrefix(q, "const ")
	q = strings.TrimSpace(strings.TrimSuffix(q, "*"))
	if strings.ContainsAny(q, "(<[ ") {
		return ""
	}
	return q
}

func packageOf(rel string) string {
	d := filepath.ToSlash(filepath.Dir(rel))
	if d == "." || d == "" {
		return strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	}
	return d
}

func lastSegment(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

func relTo(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(r)
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}
