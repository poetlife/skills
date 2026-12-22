#!/usr/bin/env python3
"""Harness 文档断链与索引一致性检查器（L0 静态门禁）。

零外部依赖（仅使用 Python 3 标准库），可直接复制到目标项目的 scripts/check_docs.py
并接入 make lint / make check / pre-commit，也可在初始化/补全后的冷启动 Walk Test 中直接运行。

检查规则：
- docs/broken-link          : 入口文件、README.md 与 docs/**/*.md 中的本地相对 Markdown 链接无法解析
- docs/broken-backtick-path : 现态文档中反引号引用的仓内文件路径（含 `{a,b}.ext` 花括号展开）不存在
- docs/registry-orphan      : docs/debugging/records/*.md 或 docs/evolution/reports/*.md 未在对应 registry.md 登记
- docs/entry-leaks-record   : 项目入口文件（CODEBUDDY.md / CLAUDE.md / AGENTS.md）直接链接了单篇 record/report
- docs/entry-bloat          : 项目入口文件行数超过 --max-entry-lines 上限（默认 200，设为 0 关闭）

退出码：
- 0: 全部通过
- 1: 存在至少一条违规
- 2: 工具运行异常（路径不存在、空扫描保护触发或参数错误）
"""

from __future__ import annotations

import argparse
import json
import re
import sys
import urllib.parse
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Iterable

try:
    sys.stdout.reconfigure(encoding="utf-8")
except Exception:
    pass

ENTRY_FILES = ("CODEBUDDY.md", "CLAUDE.md", "AGENTS.md")
DEFAULT_SKIP_DIRS = {".git", "node_modules", ".venv", "venv", "__pycache__", "_archive"}
REGISTRY_SPECS = (
    ("docs/debugging/registry.md", "docs/debugging/records"),
    ("docs/evolution/registry.md", "docs/evolution/reports"),
)
LEAK_PREFIXES = ("docs/debugging/records/", "docs/evolution/reports/")

MD_LINK_RE = re.compile(r"!?\[[^\]]*\]\((<[^>]+>|[^)\s]+)(?:\s+\"[^\"]*\")?\)")
INLINE_CODE_RE = re.compile(r"`[^`\n]+`")
SCHEME_RE = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")

MAX_BRACE_EXPANDED_PATHS = 64
BACKTICK_FORBIDDEN_CHARS = set(" \t\r\n*<>$[]()|?;\"'")
BACKTICK_PATH_EXTENSIONS = {
    ".go",
    ".ts",
    ".tsx",
    ".js",
    ".jsx",
    ".mjs",
    ".cjs",
    ".py",
    ".rs",
    ".java",
    ".kt",
    ".c",
    ".h",
    ".cpp",
    ".cc",
    ".hpp",
    ".proto",
    ".sql",
    ".md",
    ".yaml",
    ".yml",
    ".json",
    ".toml",
    ".sh",
}
HISTORICAL_SNAPSHOT_PREFIXES = ("docs/debugging/records/", "docs/evolution/reports/")


@dataclass
class Violation:
    rule_id: str
    file: str
    line: int
    target: str
    message: str
    hint: str


def iter_lines_outside_fences(text: str) -> Iterable[tuple[int, str]]:
    """逐行产出围栏代码块之外的 (1-based line_no, line)。"""
    fence: str | None = None
    for idx, line in enumerate(text.splitlines(), start=1):
        stripped = line.lstrip()
        if stripped.startswith("```") or stripped.startswith("~~~"):
            mark = stripped[:3]
            if fence is None:
                fence = mark
            elif fence == mark:
                fence = None
            continue
        if fence is None:
            yield idx, line


def extract_markdown_links(text: str) -> list[tuple[int, str]]:
    """提取正文中非代码块、非行内代码的 Markdown 链接目标，返回 (line_no, raw_target)。"""
    results: list[tuple[int, str]] = []
    for line_no, line in iter_lines_outside_fences(text):
        cleaned = INLINE_CODE_RE.sub("", line)
        for match in MD_LINK_RE.finditer(cleaned):
            raw = match.group(1).strip()
            if raw.startswith("<") and raw.endswith(">"):
                raw = raw[1:-1].strip()
            results.append((line_no, raw))
    return results


def is_local_link(target: str) -> bool:
    """判断链接目标是否为需要校验的本地相对路径。"""
    if not target or target.startswith("#"):
        return False
    if SCHEME_RE.match(target):
        return False
    # 跳过模板占位符，如 <module>.md 或 {name}.md
    if any(ch in target for ch in "{}<>"):
        return False
    return True


def resolve_local_target(source_file: Path, target: str) -> Path:
    """将 Markdown 相对链接解析为绝对路径（去除 #anchor 与 URL 转义）。"""
    path_part = target.split("#", 1)[0].split("?", 1)[0]
    unquoted = urllib.parse.unquote(path_part)
    return (source_file.parent / unquoted).resolve()


def expand_brace_pattern(pattern: str, limit: int = MAX_BRACE_EXPANDED_PATHS) -> list[str] | None:
    """递归展开平衡花括号集合（如 `dir/{a,b}/{c,d}.go`）；跳过单选项占位符、空选项与嵌套花括号。"""
    open_idx = pattern.find("{")
    if open_idx < 0:
        if "}" in pattern:
            return None
        return [pattern]
    close_idx = pattern.find("}", open_idx + 1)
    if close_idx < 0:
        return None
    inner = pattern[open_idx + 1 : close_idx]
    if not inner or "{" in inner:
        return None
    opts = [opt.strip() for opt in inner.split(",")]
    if len(opts) < 2 or any(not opt for opt in opts):
        return None

    prefix = pattern[:open_idx]
    suffix = pattern[close_idx + 1 :]
    results: list[str] = []
    for opt in opts:
        remaining = limit - len(results)
        if remaining <= 0:
            return None
        sub = expand_brace_pattern(prefix + opt + suffix, remaining)
        if sub is None:
            return None
        results.extend(sub)
        if len(results) > limit:
            return None
    return results


def parse_single_backtick_repo_path(raw: str, valid_top_dirs: set[str]) -> str | None:
    """校验单条已展开反引号文本是否明确指向仓内具体相对文件路径。"""
    if not raw or any(ch in BACKTICK_FORBIDDEN_CHARS for ch in raw) or "{" in raw or "}" in raw or "," in raw:
        return None
    if SCHEME_RE.match(raw):
        return None

    candidate = raw.split("#", 1)[0]
    if ":" in candidate:
        candidate = candidate.split(":", 1)[0]
    if not candidate or candidate.startswith("/") or "\\" in candidate:
        return None

    parts = Path(candidate).parts
    if len(parts) < 2 or ".." in parts:
        return None
    if parts[0] not in valid_top_dirs:
        return None

    ext = Path(candidate).suffix.lower()
    if ext not in BACKTICK_PATH_EXTENSIONS:
        return None
    return Path(*parts).as_posix()


def extract_backtick_repo_paths(text: str, valid_top_dirs: set[str]) -> list[tuple[int, str, str]]:
    """提取正文中非代码块的行内反引号仓内文件路径（含 `{a,b}.ext` 展开），返回 (line_no, raw_expr, expanded_path)。"""
    results: list[tuple[int, str, str]] = []
    if not valid_top_dirs:
        return results

    for line_no, line in iter_lines_outside_fences(text):
        for match in INLINE_CODE_RE.finditer(line):
            raw = match.group(0)[1:-1].strip()
            if not raw or any(ch in BACKTICK_FORBIDDEN_CHARS for ch in raw) or "..." in raw:
                continue
            if "{" in raw or "}" in raw:
                expanded = expand_brace_pattern(raw, MAX_BRACE_EXPANDED_PATHS)
                if not expanded:
                    continue
            else:
                if "," in raw:
                    continue
                expanded = [raw]
            for item in expanded:
                parsed = parse_single_backtick_repo_path(item, valid_top_dirs)
                if parsed is not None:
                    results.append((line_no, raw, parsed))
    return results


def collect_top_level_dirs(root: Path, skip_dirs: set[str]) -> set[str]:
    """收集项目根目录下实际存在的非隐藏一级目录名，用于反引号路径低误报锚定。"""
    dirs: set[str] = set()
    for child in root.iterdir():
        if child.is_dir() and not child.name.startswith(".") and child.name not in skip_dirs:
            dirs.add(child.name)
    return dirs


def collect_target_files(root: Path, skip_dirs: set[str]) -> tuple[list[Path], list[Path]]:
    """收集需要检查的入口文件列表与全量目标 Markdown 文件列表。"""
    entry_files: list[Path] = []
    all_files: list[Path] = []

    for name in ENTRY_FILES:
        candidate = root / name
        if candidate.is_file():
            entry_files.append(candidate)
            all_files.append(candidate)

    readme = root / "README.md"
    if readme.is_file():
        all_files.append(readme)

    docs_dir = root / "docs"
    if docs_dir.is_dir():
        for md in sorted(docs_dir.rglob("*.md")):
            rel_parts = md.relative_to(root).parts[:-1]
            if any(part.startswith(".") or part in skip_dirs for part in rel_parts):
                continue
            all_files.append(md)

    return entry_files, all_files


def check_project(
    root: Path,
    *,
    max_entry_lines: int = 200,
    skip_dirs: set[str] | None = None,
    check_backtick_paths: bool = True,
) -> tuple[dict[str, object], list[Violation], str | None]:
    """执行全套文档门禁检查，返回 (摘要, 违例列表, 工具错误信息)。"""
    if not root.is_dir():
        return {}, [], f"目标根目录不存在或不是目录: {root}"

    skip = set(DEFAULT_SKIP_DIRS)
    if skip_dirs:
        skip.update(skip_dirs)

    entry_files, all_files = collect_target_files(root, skip)
    if not all_files:
        return (
            {},
            [],
            f"空扫描保护触发：{root} 下未找到任何入口文件（{', '.join(ENTRY_FILES)}）、README.md 或 docs/**/*.md",
        )

    violations: list[Violation] = []
    links_checked = 0
    backtick_paths_checked = 0
    resolved_links_by_file: dict[Path, set[Path]] = {}
    valid_top_dirs = collect_top_level_dirs(root, skip) if check_backtick_paths else set()
    root_resolved = root.resolve()

    # 1. 入口体量检查（docs/entry-bloat）
    if max_entry_lines > 0:
        for entry in entry_files:
            line_count = len(entry.read_text(encoding="utf-8-sig", errors="replace").splitlines())
            if line_count > max_entry_lines:
                violations.append(
                    Violation(
                        rule_id="docs/entry-bloat",
                        file=entry.relative_to(root).as_posix(),
                        line=1,
                        target=f"{line_count} lines",
                        message=f"入口文件行数 {line_count} 超过上限 {max_entry_lines}",
                        hint="入口文件只保留导航与高阶红线，将细则下沉到 docs/ 并改用相对链接",
                    )
                )

    entry_set = {p.resolve() for p in entry_files}

    # 2. 本地相对链接检查（docs/broken-link）+ 入口防泄露检查（docs/entry-leaks-record）
    for md_file in all_files:
        rel_file = md_file.relative_to(root).as_posix()
        text = md_file.read_text(encoding="utf-8-sig", errors="replace")
        resolved_set: set[Path] = set()
        for line_no, raw_target in extract_markdown_links(text):
            if not is_local_link(raw_target):
                continue
            links_checked += 1
            resolved = resolve_local_target(md_file, raw_target)
            if not resolved.exists():
                violations.append(
                    Violation(
                        rule_id="docs/broken-link",
                        file=rel_file,
                        line=line_no,
                        target=raw_target,
                        message=f"本地链接目标不存在: {raw_target}",
                        hint="修正相对路径、补齐目标文件，或删除已废弃的链接",
                    )
                )
                continue

            resolved_set.add(resolved)

            if md_file.resolve() in entry_set:
                try:
                    rel_target = resolved.relative_to(root).as_posix()
                except ValueError:
                    rel_target = ""
                if any(rel_target.startswith(prefix) for prefix in LEAK_PREFIXES):
                    violations.append(
                        Violation(
                            rule_id="docs/entry-leaks-record",
                            file=rel_file,
                            line=line_no,
                            target=raw_target,
                            message=f"入口文件不得直接链接索引库单篇记录: {rel_target}",
                            hint="单篇 record/report 仅登记在对应 registry.md，入口文件只链接 registry.md",
                        )
                    )

        resolved_links_by_file[md_file.resolve()] = resolved_set

        # 2b. 现态文档反引号仓内路径检查（docs/broken-backtick-path，含 `{a,b}.ext` 展开；跳过历史快照）
        if check_backtick_paths and not any(rel_file.startswith(p) for p in HISTORICAL_SNAPSHOT_PREFIXES):
            for line_no, raw_expr, expanded_path in extract_backtick_repo_paths(text, valid_top_dirs):
                backtick_paths_checked += 1
                candidate = (root / expanded_path).resolve()
                try:
                    candidate.relative_to(root_resolved)
                except ValueError:
                    continue
                if not candidate.exists():
                    if "{" in raw_expr:
                        detail = f"反引号路径引用 `{raw_expr}` 失效（展开项 `{expanded_path}` 不存在）"
                    elif raw_expr != expanded_path:
                        detail = f"反引号路径引用 `{raw_expr}` 失效（路径 `{expanded_path}` 不存在）"
                    else:
                        detail = f"反引号路径引用 `{raw_expr}` 不存在"
                    violations.append(
                        Violation(
                            rule_id="docs/broken-backtick-path",
                            file=rel_file,
                            line=line_no,
                            target=expanded_path,
                            message=detail,
                            hint="同步更新重构后的仓内文件路径，或移除已删除文件的过时引用",
                        )
                    )

    # 3. 索引库双向一致性检查（docs/registry-orphan）
    for registry_rel, records_rel in REGISTRY_SPECS:
        records_dir = root / records_rel
        if not records_dir.is_dir():
            continue
        record_files = sorted(
            p for p in records_dir.rglob("*.md") if p.name.lower() != "readme.md"
        )
        if not record_files:
            continue

        registry_path = root / registry_rel
        if not registry_path.is_file():
            violations.append(
                Violation(
                    rule_id="docs/registry-orphan",
                    file=records_rel,
                    line=1,
                    target=registry_rel,
                    message=f"存在 {len(record_files)} 篇记录文件，但缺少索引文件 {registry_rel}",
                    hint=f"创建 {registry_rel} 并将 {records_rel}/ 下的记录逐一登记",
                )
            )
            continue

        linked_targets = resolved_links_by_file.get(registry_path.resolve(), set())
        for rec in record_files:
            if rec.resolve() not in linked_targets:
                rec_rel = rec.relative_to(root).as_posix()
                violations.append(
                    Violation(
                        rule_id="docs/registry-orphan",
                        file=rec_rel,
                        line=1,
                        target=registry_rel,
                        message=f"孤儿记录文件未在 {registry_rel} 中以链接形式登记",
                        hint=f"在 {registry_rel} 表格中补充指向该文件的相对链接，或删除无效文件",
                    )
                )

    summary = {
        "passed": len(violations) == 0,
        "root": root.as_posix(),
        "files_checked": len(all_files),
        "links_checked": links_checked,
        "backtick_paths_checked": backtick_paths_checked,
        "violations": [asdict(v) for v in violations],
    }
    return summary, violations, None


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Harness L0 文档断链与索引一致性静态检查器（零外部依赖）。"
    )
    parser.add_argument(
        "root",
        nargs="?",
        default=".",
        help="目标项目根目录（默认当前目录）",
    )
    parser.add_argument(
        "--max-entry-lines",
        type=int,
        default=200,
        help="项目入口文件（CODEBUDDY.md / CLAUDE.md / AGENTS.md）最大行数上限，0 表示关闭（默认 200）",
    )
    parser.add_argument(
        "--skip",
        action="append",
        default=[],
        help="额外跳过扫描的子目录名（可重复传入）",
    )
    parser.add_argument(
        "--no-backtick-paths",
        action="store_true",
        help="关闭现态文档中反引号仓内文件路径（含 `{a,b}.ext` 花括号展开）存在性校验",
    )
    parser.add_argument(
        "--json",
        action="store_true",
        help="以机器可读 JSON 格式输出诊断结果",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)

    if args.max_entry_lines < 0:
        print("ERROR: --max-entry-lines 不能为负数", file=sys.stderr)
        return 2

    root = Path(args.root).resolve()
    summary, violations, tool_err = check_project(
        root,
        max_entry_lines=args.max_entry_lines,
        skip_dirs=set(args.skip),
        check_backtick_paths=not args.no_backtick_paths,
    )

    if tool_err:
        if args.json:
            print(json.dumps({"passed": False, "error": tool_err}, ensure_ascii=False, indent=2))
        else:
            print(f"[ERROR] {tool_err}", file=sys.stderr)
        return 2

    if args.json:
        print(json.dumps(summary, ensure_ascii=False, indent=2))
    else:
        for v in violations:
            print(f"{v.file}:{v.line}: [{v.rule_id}] {v.message} -> {v.hint}")
        status = "PASS" if not violations else "FAIL"
        print(
            f"[{status}] {summary['files_checked']} files, "
            f"{summary['links_checked']} links, "
            f"{summary['backtick_paths_checked']} backtick paths checked, {len(violations)} violations"
        )

    return 0 if not violations else 1


if __name__ == "__main__":
    sys.exit(main())
