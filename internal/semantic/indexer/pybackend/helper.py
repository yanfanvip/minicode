"""Python analysis helper built on the standard library only.

Emits the neutral backend contract on stdout as JSON.

What this can do: `symtable` is CPython's own symbol-table builder, so scope and
binding are authoritative rather than inferred - it knows a name is local, a
parameter, or a reference to an enclosing global.

What it cannot do: the standard library ships no type checker. Two receiver shapes
are still recoverable syntactically and are handled - `self`/`cls` inside a method,
and a local built by calling a constructor - because the syntax baseline this
replaces already resolved both, and losing them would make the override a
regression. Everything past that (a receiver from a parameter, a return value, an
attribute chain) has no type and is recorded as a bare member name, which the merge
drops if nothing matches. Closing that gap needs mypy or pyright, which are
third-party.

Nothing here executes the analysed code. `ast` and `symtable` only parse.
"""

import ast
import json
import os
import sys
import symtable

SKIP_DIRS = {
    "node_modules", ".git", "dist", "build", "out", "__pycache__",
    ".venv", "venv", "env", "coverage", ".cache", ".minicode",
    ".tox", ".mypy_cache", ".pytest_cache", "site-packages",
}

MAX_FILES = 4000
MAX_BYTES = 2 * 1024 * 1024


def collect_files(root):
    out = []
    for base, dirs, names in os.walk(root):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS and not d.startswith(".")]
        for n in names:
            if not n.endswith(".py"):
                continue
            p = os.path.join(base, n)
            try:
                if os.path.getsize(p) > MAX_BYTES:
                    continue
            except OSError:
                continue
            out.append(p)
            if len(out) >= MAX_FILES:
                return out
    return out


def rel(root, path):
    return os.path.relpath(path, root).replace(os.sep, "/")


def package_of(relpath):
    """Packages mirror what the baseline stores for languages without them."""
    d = os.path.dirname(relpath)
    if not d:
        return os.path.basename(relpath)[:-3]
    return d


def is_exported(name):
    return not name.startswith("_")


class Collector(ast.NodeVisitor):
    """Walks one module, recording declarations and the scope each reference sits in."""

    def __init__(self, relpath, pkg, table, class_names):
        self.rel = relpath
        self.pkg = pkg
        self.symbols = []
        self.references = []
        self.implementations = []
        # Classes declared in this module, used to type a local built by calling a
        # constructor. Without this the backend would resolve fewer method calls
        # than the syntax baseline it replaces, making the override a regression.
        self.class_names = class_names
        # local variable -> class name, per function scope.
        self.local_types = [{}]
        # Stack of (kind, name) for the declaration currently being walked, which
        # is the referring side of any reference found inside it.
        self.owners = []
        # Scope tables keep the authoritative local/global answer per function.
        self.tables = [table]

    # ── scope helpers ────────────────────────────────────────────────────────

    def _child_table(self, name, lineno):
        top = self.tables[-1]
        try:
            for child in top.get_children():
                if child.get_name() == name and child.get_lineno() == lineno:
                    return child
        except Exception:
            pass
        return None

    def _is_local(self, name):
        """True when the name binds inside the current function scope."""
        for table in reversed(self.tables):
            try:
                sym = table.lookup(name)
            except KeyError:
                continue
            if table.get_type() == "function" and sym.is_local() and not sym.is_global():
                return True
            return False
        return False

    def _enclosing(self):
        for kind, name in reversed(self.owners):
            if kind in ("function", "method", "variable"):
                return name
        for kind, name in reversed(self.owners):
            return name
        return ""

    def _qualified(self, name):
        for kind, owner in reversed(self.owners):
            if kind == "class":
                return owner + "." + name
        return name

    def _enclosing_class(self):
        for kind, owner in reversed(self.owners):
            if kind == "class":
                return owner
        return ""

    def _receiver_type(self, node):
        """The class a receiver expression denotes, when that is knowable."""
        if not isinstance(node, ast.Name):
            return ""
        for scope in reversed(self.local_types):
            if node.id in scope:
                return scope[node.id]
        return ""

    # ── declarations ─────────────────────────────────────────────────────────

    def _record(self, name, kind, node):
        self.symbols.append({
            "package": self.pkg,
            "name": name,
            "kind": kind,
            "filePath": self.rel,
            "line": getattr(node, "lineno", 0),
            "endLine": getattr(node, "end_lineno", 0) or getattr(node, "lineno", 0),
            "signature": "",
            "typeRef": "",
            "exported": is_exported(name.split(".")[-1]),
        })

    def visit_ClassDef(self, node):
        qualified = self._qualified(node.name)
        kind = "type"
        # Detect ABC and Protocol by checking base classes.
        for base in node.bases:
            base_name = base.id if isinstance(base, ast.Name) else (
                base.attr if isinstance(base, ast.Attribute) else "")
            if base_name in ("ABC", "Protocol", "metaclass=ABCMeta") or "ABC" in base_name or "Protocol" in base_name:
                kind = "interface"
                break
        self._record(qualified, kind, node)
        # Base classes are the closest thing Python has to a declared interface.
        for base in node.bases:
            base_name = base.id if isinstance(base, ast.Name) else (
                base.attr if isinstance(base, ast.Attribute) else "")
            if base_name and base_name not in ("object",):
                self.implementations.append({
                    "typePackage": self.pkg,
                    "typeName": qualified,
                    "ifacePackage": self.pkg,
                    "ifaceName": base_name,
                })
        child = self._child_table(node.name, node.lineno)
        self.owners.append(("class", qualified))
        if child is not None:
            self.tables.append(child)
        self.generic_visit(node)
        if child is not None:
            self.tables.pop()
        self.owners.pop()

    def _visit_function(self, node):
        in_class = any(kind == "class" for kind, _ in self.owners)
        qualified = self._qualified(node.name)
        self._record(qualified, "method" if in_class else "function", node)
        child = self._child_table(node.name, node.lineno)
        self.owners.append(("method" if in_class else "function", qualified))
        if child is not None:
            self.tables.append(child)
        self.local_types.append({})
        # Inside a method, self and cls denote the enclosing class.
        cls = self._enclosing_class()
        if in_class and cls:
            args = node.args.args
            if args:
                self.local_types[-1][args[0].arg] = cls
        self.generic_visit(node)
        self.local_types.pop()
        if child is not None:
            self.tables.pop()
        self.owners.pop()

    visit_FunctionDef = _visit_function
    visit_AsyncFunctionDef = _visit_function

    def visit_Assign(self, node):
        # A local built by calling a constructor gets that class as its type.
        if isinstance(node.value, ast.Call) and isinstance(node.value.func, ast.Name):
            cls = node.value.func.id
            if cls in self.class_names:
                for target in node.targets:
                    if isinstance(target, ast.Name):
                        self.local_types[-1][target.id] = cls

        # Inside a class, self.x = ... is a field declaration.
        in_class = any(kind == "class" for kind, _ in self.owners)
        if in_class:
            for target in node.targets:
                if isinstance(target, ast.Attribute) and isinstance(target.value, ast.Name):
                    if target.value.id in ("self", "cls") and target.attr != "_":
                        # Record as a field of the enclosing class.
                        cls = self._enclosing_class()
                        if cls:
                            qualified = cls + "." + target.attr
                            self._record(qualified, "field", target)

        # Only module-level assignments are workspace symbols; locals are not.
        at_module = not self.owners
        for target in node.targets:
            if isinstance(target, ast.Name):
                if at_module:
                    self._record(target.id, "variable", target)
                    self.owners.append(("variable", target.id))
                    self.visit(node.value)
                    self.owners.pop()
                    return
        self.generic_visit(node)

    def visit_AnnAssign(self, node):
        """Handle annotated assignments: x: int = 5, also self.x: str"""
        in_class = any(kind == "class" for kind, _ in self.owners)
        if in_class and isinstance(node.target, ast.Attribute) and isinstance(node.target.value, ast.Name):
            if node.target.value.id in ("self", "cls") and node.target.attr != "_":
                cls = self._enclosing_class()
                if cls:
                    qualified = cls + "." + node.target.attr
                    self._record(qualified, "field", node)
        # Also handle module-level annotated assignments.
        if not self.owners and isinstance(node.target, ast.Name):
            self._record(node.target.id, "variable", node)
        self.generic_visit(node)

    # ── references ───────────────────────────────────────────────────────────

    def _add_ref(self, name, node, is_call, is_write):
        if not name or self._is_local(name):
            # A local binding cannot denote a project symbol.
            return
        frm = self._enclosing()
        if not frm or frm == name:
            return
        self.references.append({
            "fromPackage": self.pkg,
            "fromSymbol": frm,
            "toPackage": self.pkg,
            "toSymbol": name,
            "filePath": self.rel,
            "line": getattr(node, "lineno", 0),
            "isCall": is_call,
            "isWrite": is_write,
        })

    def visit_Call(self, node):
        f = node.func
        if isinstance(f, ast.Name):
            self._add_ref(f.id, node, True, False)
        elif isinstance(f, ast.Attribute):
            # Qualify the member when the receiver's class is knowable: self/cls
            # inside a method, or a local built by calling a constructor. Otherwise
            # record the bare name and let the merge drop it if nothing matches -
            # guessing a same-named method elsewhere would be worse than no edge.
            owner = self._receiver_type(f.value)
            self._add_ref(owner + "." + f.attr if owner else f.attr, node, True, False)
        for a in node.args:
            self.visit(a)
        for k in node.keywords:
            self.visit(k.value)

    def visit_Name(self, node):
        if isinstance(node.ctx, ast.Store):
            self._add_ref(node.id, node, False, True)
        elif isinstance(node.ctx, ast.Load):
            self._add_ref(node.id, node, False, False)

    def visit_Attribute(self, node):
        if isinstance(node.ctx, ast.Store):
            self._add_ref(node.attr, node, False, True)
        self.generic_visit(node)


def analyse(root, path):
    relpath = rel(root, path)
    try:
        with open(path, "r", encoding="utf-8", errors="replace") as fh:
            src = fh.read()
    except OSError as exc:
        return None, f"{relpath}: {exc}"
    try:
        tree = ast.parse(src, filename=relpath)
        table = symtable.symtable(src, relpath, "exec")
    except (SyntaxError, ValueError) as exc:
        return None, f"{relpath}: {exc}"

    class_names = {
        n.name for n in ast.walk(tree) if isinstance(n, ast.ClassDef)
    }
    c = Collector(relpath, package_of(relpath), table, class_names)
    c.visit(tree)
    return c, None


def main():
    if len(sys.argv) < 2:
        sys.stderr.write("usage: helper.py <projectDir>\n")
        sys.exit(2)
    root = sys.argv[1]

    symbols, references, implementations, files, errors = [], [], [], [], []
    degraded = False

    for path in collect_files(root):
        c, err = analyse(root, path)
        if err:
            degraded = True
            if len(errors) < 20:
                errors.append(err)
            continue
        if c is None:
            continue
        symbols.extend(c.symbols)
        references.extend(c.references)
        implementations.extend(c.implementations)
        files.append(c.rel)

    json.dump({
        "symbols": symbols,
        "references": references,
        "implementations": implementations,
        "files": sorted(set(files)),
        "degraded": degraded,
        "errors": errors,
        "language": "python",
    }, sys.stdout)


if __name__ == "__main__":
    main()
