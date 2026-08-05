// TypeScript Compiler API helper.
//
// Emits the neutral backend contract on stdout as JSON. This covers JavaScript as
// well as TypeScript: allowJs makes the same checker walk .js files, and its
// inference is still far better than reading syntax alone.
//
// The project's own `typescript` is preferred over any bundled copy. A project
// using newer syntax than the compiler we resolve would simply fail to parse, and
// the version that definitely understands the code is the one it depends on.

'use strict';

const path = require('path');
const fs = require('fs');

function loadTypeScript(projectDir) {
  const candidates = [
    path.join(projectDir, 'node_modules', 'typescript'),
    'typescript',
  ];
  for (const c of candidates) {
    try {
      return require(c);
    } catch (_) {
      // Try the next candidate.
    }
  }
  return null;
}

function findConfig(ts, projectDir) {
  const found = ts.findConfigFile(projectDir, ts.sys.fileExists, 'tsconfig.json');
  if (found && found.startsWith(projectDir.replace(/\\/g, '/').slice(0, 2))) return found;
  return found || null;
}

/** Collect .ts/.tsx/.js/.jsx files when there is no tsconfig to describe the program. */
function scanFiles(dir, out, depth) {
  if (depth > 12 || out.length > 4000) return out;
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch (_) {
    return out;
  }
  const skip = new Set([
    'node_modules', '.git', 'dist', 'build', 'out', 'coverage',
    '.next', '.nuxt', '.cache', 'vendor', '.minicode',
  ]);
  for (const e of entries) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) {
      if (skip.has(e.name) || e.name.startsWith('.')) continue;
      scanFiles(p, out, depth + 1);
    } else if (/\.(ts|tsx|mts|cts|js|jsx|mjs|cjs)$/.test(e.name) && !/\.d\.ts$/.test(e.name)) {
      out.push(p);
    }
  }
  return out;
}

function main() {
  const projectDir = process.argv[2];
  if (!projectDir) {
    process.stderr.write('usage: index.js <projectDir>\n');
    process.exit(2);
  }
  const ts = loadTypeScript(projectDir);
  if (!ts) {
    process.stdout.write(JSON.stringify({
      symbols: [], references: [], files: [], degraded: true,
      errors: ['未找到 typescript 包：项目未安装依赖，或该目录不是 TS/JS 工程'],
    }));
    return;
  }

  const errors = [];
  let degraded = false;
  let rootNames = [];
  let options = { allowJs: true, checkJs: false, noEmit: true };

  const configPath = findConfig(ts, projectDir);
  if (configPath && fs.existsSync(configPath)) {
    const parsed = ts.getParsedCommandLineOfConfigFile(configPath, {}, {
      ...ts.sys,
      onUnRecoverableConfigFileDiagnostic: (d) => {
        errors.push(ts.flattenDiagnosticMessageText(d.messageText, ' '));
        degraded = true;
      },
    });
    if (parsed) {
      rootNames = parsed.fileNames;
      options = { ...parsed.options, allowJs: true, noEmit: true };
    }
  }
  if (rootNames.length === 0) {
    // No usable tsconfig: build a program from what is on disk. Types from
    // dependencies may be missing, which is reported rather than hidden.
    rootNames = scanFiles(projectDir, [], 0);
    degraded = true;
    errors.push('未找到可用的 tsconfig.json，按目录扫描构建程序，第三方类型可能缺失');
  }
  if (rootNames.length === 0) {
    process.stdout.write(JSON.stringify({
      symbols: [], references: [], files: [], degraded: true,
      errors: ['未找到 TypeScript/JavaScript 源文件'],
    }));
    return;
  }

  const program = ts.createProgram(rootNames, options);
  const checker = program.getTypeChecker();

  const norm = (p) => path.relative(projectDir, p).split(path.sep).join('/');
  const inProject = (p) => {
    const r = norm(p);
    return r && !r.startsWith('..') && !r.includes('node_modules/');
  };
  // Packages mirror what the baseline stores for languages without them: the
  // directory holding the file.
  const pkgOf = (rel) => {
    const d = path.posix.dirname(rel);
    return d === '.' ? path.posix.basename(rel).replace(/\.[^.]+$/, '') : d;
  };

  const symbols = [];
  const references = [];
  const implementations = [];
  const files = new Set();
  const symbolKeys = new Set();
  const refKeys = new Set();

  // Where a declaration lives, as (package, qualified name), so a reference can
  // point at the same identity the symbol table stores.
  const declIdentity = new Map();

  function ownerOf(node) {
    let cur = node.parent;
    while (cur) {
      if (ts.isClassDeclaration(cur) || ts.isInterfaceDeclaration(cur) ||
          ts.isEnumDeclaration(cur) || ts.isClassExpression(cur)) {
        return cur.name ? cur.name.getText() : '';
      }
      cur = cur.parent;
    }
    return '';
  }

  function kindOf(node) {
    if (ts.isClassDeclaration(node) || ts.isClassExpression(node)) return 'type';
    if (ts.isInterfaceDeclaration(node)) return 'interface';
    if (ts.isEnumDeclaration(node)) return 'enum';
    if (ts.isTypeAliasDeclaration(node)) return 'type';
    if (ts.isMethodDeclaration(node) || ts.isMethodSignature(node)) return 'method';
    if (ts.isConstructorDeclaration(node)) return 'constructor';
    if (ts.isFunctionDeclaration(node)) return 'function';
    if (ts.isPropertyDeclaration(node) || ts.isPropertySignature(node)) return 'variable';
    if (ts.isVariableDeclaration(node)) return 'variable';
    return 'variable';
  }

  function isExported(node) {
    const mods = ts.getCombinedModifierFlags(node);
    if (mods & ts.ModifierFlags.Export) return true;
    if (mods & ts.ModifierFlags.Private) return false;
    // A member with no explicit modifier is reachable from outside its class.
    return !(node.name && node.name.getText().startsWith('_'));
  }

  function typeRefOf(node) {
    try {
      const t = checker.getTypeAtLocation(node);
      let s = checker.typeToString(t);
      s = s.replace(/\[\]$/, '').replace(/\s*\|\s*(null|undefined)$/g, '');
      // Only a named type is useful for chained resolution.
      return /^[A-Za-z_$][A-Za-z0-9_$]*$/.test(s) ? s : '';
    } catch (_) {
      return '';
    }
  }

  /** The declaration enclosing a position, which is the referring side. */
  function enclosingName(node) {
    let cur = node.parent;
    while (cur) {
      if (ts.isMethodDeclaration(cur) || ts.isFunctionDeclaration(cur) ||
          ts.isConstructorDeclaration(cur) || ts.isGetAccessor(cur) || ts.isSetAccessor(cur)) {
        const base = ts.isConstructorDeclaration(cur) ? 'constructor'
          : (cur.name ? cur.name.getText() : '');
        if (!base) { cur = cur.parent; continue; }
        const owner = ownerOf(cur);
        return owner ? owner + '.' + base : base;
      }
      // A module-level initializer belongs to the name being declared: a registry
      // built as `export const X = { fn: helper() }` calls helper from no function.
      if (ts.isVariableDeclaration(cur) && cur.name && ts.isIdentifier(cur.name)) {
        return cur.name.getText();
      }
      if (ts.isClassDeclaration(cur) || ts.isInterfaceDeclaration(cur)) {
        return cur.name ? cur.name.getText() : '';
      }
      cur = cur.parent;
    }
    return '';
  }

  function recordSymbol(node, nameNode) {
    const sf = node.getSourceFile();
    const rel = norm(sf.fileName);
    const name = nameNode.getText();
    if (!name || name === 'default') return;
    const owner = ownerOf(node);
    const qualified = owner ? owner + '.' + name : name;
    const pkg = pkgOf(rel);
    const line = sf.getLineAndCharacterOfPosition(nameNode.getStart()).line + 1;
    const key = pkg + '|' + qualified + '|' + rel + '|' + line;
    if (symbolKeys.has(key)) return;
    symbolKeys.add(key);
    files.add(rel);

    let signature = '';
    try {
      signature = node.getText().split('\n')[0].slice(0, 200);
    } catch (_) { /* ignore */ }

    symbols.push({
      package: pkg,
      name: qualified,
      kind: kindOf(node),
      filePath: rel,
      line,
      endLine: sf.getLineAndCharacterOfPosition(node.getEnd()).line + 1,
      signature,
      typeRef: typeRefOf(nameNode),
      exported: isExported(node),
    });

    const sym = checker.getSymbolAtLocation(nameNode);
    if (sym) declIdentity.set(sym, { pkg, name: qualified });
  }

  for (const sf of program.getSourceFiles()) {
    if (sf.isDeclarationFile || !inProject(sf.fileName)) continue;

    // Declarations first, so references can resolve against a populated table.
    const visitDecl = (node) => {
      if ((ts.isClassDeclaration(node) || ts.isInterfaceDeclaration(node) ||
           ts.isEnumDeclaration(node) || ts.isTypeAliasDeclaration(node) ||
           ts.isFunctionDeclaration(node) || ts.isMethodDeclaration(node) ||
           ts.isMethodSignature(node) || ts.isPropertyDeclaration(node) ||
           ts.isPropertySignature(node)) && node.name) {
        recordSymbol(node, node.name);
      } else if (ts.isVariableDeclaration(node) && node.name && ts.isIdentifier(node.name)) {
        // Only module-level variables are workspace symbols; locals are not.
        let p = node.parent;
        while (p && !ts.isSourceFile(p) && !ts.isBlock(p) && !ts.isFunctionLike(p)) p = p.parent;
        if (p && ts.isSourceFile(p)) recordSymbol(node, node.name);
      }
      ts.forEachChild(node, visitDecl);
    };
    ts.forEachChild(sf, visitDecl);
  }

  for (const sf of program.getSourceFiles()) {
    if (sf.isDeclarationFile || !inProject(sf.fileName)) continue;
    const rel = norm(sf.fileName);
    const fromPkg = pkgOf(rel);

    const visitRef = (node) => {
      if (ts.isIdentifier(node) || ts.isPrivateIdentifier(node)) {
        let sym = checker.getSymbolAtLocation(node);
        if (sym && sym.flags & ts.SymbolFlags.Alias) {
          try { sym = checker.getAliasedSymbol(sym); } catch (_) { /* keep original */ }
        }
        const target = sym && declIdentity.get(sym);
        if (target) {
          const from = enclosingName(node);
          const start = node.getStart();
          if (from && from !== target.name) {
            const line = sf.getLineAndCharacterOfPosition(start).line + 1;
            const key = rel + '|' + start + '|' + target.pkg + '|' + target.name;
            if (!refKeys.has(key)) {
              refKeys.add(key);
              const parent = node.parent;
              const isCall = !!parent && ((ts.isCallExpression(parent) && parent.expression === node) ||
                (ts.isPropertyAccessExpression(parent) && parent.name === node &&
                 parent.parent && ts.isCallExpression(parent.parent) && parent.parent.expression === parent) ||
                (ts.isNewExpression(parent) && parent.expression === node));
              const isWrite = !!parent && ((ts.isBinaryExpression(parent) &&
                parent.left === node && parent.operatorToken.kind === ts.SyntaxKind.EqualsToken) ||
                (ts.isPropertyAccessExpression(parent) && parent.name === node &&
                 parent.parent && ts.isBinaryExpression(parent.parent) &&
                 parent.parent.left === parent &&
                 parent.parent.operatorToken.kind === ts.SyntaxKind.EqualsToken));
              references.push({
                fromPackage: fromPkg,
                fromSymbol: from,
                toPackage: target.pkg,
                toSymbol: target.name,
                filePath: rel,
                line,
                startByte: start,
                endByte: node.getEnd(),
                isCall,
                isWrite,
              });
            }
          }
        }
      }
      ts.forEachChild(node, visitRef);
    };
    ts.forEachChild(sf, visitRef);

    // implements / extends clauses: the compiler already resolved them.
    const visitHeritage = (node) => {
      if (ts.isClassDeclaration(node) && node.name && node.heritageClauses) {
        for (const h of node.heritageClauses) {
          for (const t of h.types) {
            const nm = t.expression.getText();
            if (!nm) continue;
            implementations.push({
              typePackage: fromPkg,
              typeName: node.name.getText(),
              ifacePackage: fromPkg,
              ifaceName: nm,
            });
          }
        }
      }
      ts.forEachChild(node, visitHeritage);
    };
    ts.forEachChild(sf, visitHeritage);
  }

  process.stdout.write(JSON.stringify({
    symbols,
    references,
    implementations,
    files: Array.from(files).sort(),
    degraded,
    errors: errors.slice(0, 20),
    language: 'typescript',
  }));
}

try {
  main();
} catch (e) {
  process.stdout.write(JSON.stringify({
    symbols: [], references: [], files: [], degraded: true,
    errors: [String((e && e.stack) || e).slice(0, 500)],
  }));
}
