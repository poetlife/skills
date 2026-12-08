#!/usr/bin/env python3
"""Harness 统一形式化验证门禁（TLA+ 模型检验 & Z3 SMT 全输入证明）。

零外部依赖即可执行 `--docs-only`（仅 Python 3 标准库），可直接复制到目标项目的
`scripts/formal_check.py` 并接入 `make check` / CI。

支持两类按域独立维护的模块化目录（位于 `docs/formal/<topic>/`，由 `manifest.json` 声明）：
1. `kind: "tla"`（默认）：
   - 文档/图双向对齐：`design_doc` 存在、含 Mermaid 图与 `diagram_anchor`、回链 `docs/formal/<topic>`；
     `README.md` 链回 `design_doc`；`diagram_actions` 全部在 `<module>.tla` 中定义；
   - TLC 正反双验：正向 `spec_cfg` 必须 0 error 且核心动作覆盖率 > 0；放毒 `mutations` 必报预期不变量违背。
2. `kind: "z3"`：
   - 文档/源码双向对齐：`design_doc` 存在且回链 `docs/formal/<topic>`；`README.md` 链回 `design_doc`；
     `source_files` 均存在且 `source_symbols` 全部出现在对应源码中（防代码重构后模型脱节）；
   - Z3 正反双验：动态加载 `entry`（如 `verify.py`），校验 `PROOFS`/`MUTATIONS` 键集合与 `manifest.json`
     完全一致，正向 proofs 全部通过（UNSAT），放毒 mutations 全部命中预期反例（SAT）。

退出码：
- 0: 全部通过（或无模型/求解器未强制要求时干净跳过）
- 1: 存在对齐违规、证明失败、放毒未命中或缺少强制要求的求解器
- 2: 工具运行异常（如根目录不存在）
"""

from __future__ import annotations

import argparse
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path
from typing import Any

try:
    sys.stdout.reconfigure(encoding="utf-8")
except Exception:
    pass

DEFAULT_TLC_URL = "https://github.com/tlaplus/tlaplus/releases/download/v1.7.1/tla2tools.jar"
ACTION_DEF_RE_TMPL = r"^\s*{action}\b(?:\s*\([^)]*\))?\s*=="
COVERAGE_RE = re.compile(r"^<([A-Za-z0-9_]+)\s+line\s+\d+.*?>:\s*(\d+):(\d+)\s*$")
SKIP_DIR_NAMES = {"__pycache__", ".git", ".pytest_cache"}


def find_tlc_jar(explicit: str | None = None) -> Path | None:
    """按优先级查找本地 tla2tools.jar。"""
    candidates: list[Path] = []
    if explicit:
        candidates.append(Path(explicit))
    env_jar = os.environ.get("TLA2TOOLS_JAR", "").strip()
    if env_jar:
        candidates.append(Path(env_jar))
    candidates.extend(
        [
            Path.home() / ".cache" / "harness" / "tla2tools.jar",
            Path("/usr/local/share/tla/tla2tools.jar"),
            Path("/opt/tla/tla2tools.jar"),
        ]
    )
    for path in candidates:
        if path.is_file() and path.stat().st_size > 0:
            return path
    return None


def download_tlc_jar(dest: Path) -> Path:
    """将 tla2tools.jar 下载缓存到用户目录（不写入 git 仓库）。"""
    dest.parent.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_suffix(".jar.tmp")
    urllib.request.urlretrieve(DEFAULT_TLC_URL, tmp)
    tmp.replace(dest)
    return dest


def discover_model_dirs(formal_root: Path) -> tuple[list[Path], list[str]]:
    """发现 docs/formal/ 下的模型目录，并拦截缺少 manifest.json 的孤立目录。"""
    errors: list[str] = []
    model_dirs: list[Path] = []
    if not formal_root.exists():
        return [], []
    for entry in sorted(formal_root.iterdir()):
        if not entry.is_dir() or entry.name.startswith(".") or entry.name in SKIP_DIR_NAMES:
            continue
        manifest = entry / "manifest.json"
        if manifest.is_file():
            model_dirs.append(entry)
        else:
            errors.append(
                f"{entry.name}: 缺少 manifest.json（所有 docs/formal/* 模型目录必须声明 manifest.json）"
            )
    return model_dirs, errors


def load_manifest(root: Path, model_dir: Path) -> tuple[dict[str, Any] | None, list[str]]:
    """读取并校验 manifest.json 的基础结构与 kind 字段。"""
    rel_model = model_dir.relative_to(root).as_posix()
    manifest_path = model_dir / "manifest.json"
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except Exception as exc:
        return None, [f"{rel_model}/manifest.json 解析失败: {exc}"]
    if not isinstance(manifest, dict):
        return None, [f"{rel_model}/manifest.json 顶层必须是 JSON 对象"]
    kind = str(manifest.get("kind", "tla")).strip()
    if kind not in ("tla", "z3"):
        return None, [f"{rel_model}/manifest.json: 不支持的 kind={kind!r}（仅支持 'tla' 或 'z3'）"]
    manifest["kind"] = kind
    return manifest, []


def _check_common_doc_links(
    root: Path, model_dir: Path, manifest: dict[str, Any], *, require_mermaid: bool
) -> list[str]:
    errors: list[str] = []
    rel_model = model_dir.relative_to(root).as_posix()
    readme_path = model_dir / "README.md"
    if not readme_path.is_file():
        errors.append(f"{rel_model}: 缺少说明文档 README.md")

    design_rel = str(manifest.get("design_doc", "")).strip()
    design_path = root / design_rel
    if not design_rel or not design_path.is_file():
        errors.append(f"{rel_model}: 关联设计文档不存在: {design_rel}")
    else:
        design_text = design_path.read_text(encoding="utf-8")
        anchor = str(manifest.get("diagram_anchor", "")).strip()
        if anchor and anchor not in design_text:
            errors.append(f"{design_rel}: 找不到 manifest 声明的图锚点 {anchor!r}")
        if require_mermaid and "```mermaid" not in design_text:
            errors.append(f"{design_rel}: 未包含 Mermaid 架构/状态图（TLA+ 模型必须对准设计文档中的图）")
        if rel_model not in design_text and f"formal/{model_dir.name}" not in design_text:
            errors.append(f"{design_rel}: 未回链到形式化模型目录 {rel_model}（必须建立双向关联）")

    if readme_path.is_file() and design_rel:
        readme_text = readme_path.read_text(encoding="utf-8")
        design_name = Path(design_rel).name
        if design_name not in readme_text:
            errors.append(f"{rel_model}/README.md: 未链接关联设计文档 {design_name}")
    return errors


def check_tla_docs(root: Path, model_dir: Path, manifest: dict[str, Any]) -> list[str]:
    """校验 TLA+ 模型的文档、Mermaid 图锚点、放毒配置与动作定义对齐。"""
    errors: list[str] = []
    rel_model = model_dir.relative_to(root).as_posix()
    for key in ("module", "design_doc", "diagram_anchor", "diagram_actions", "spec_cfg", "mutations"):
        if key not in manifest:
            errors.append(f"{rel_model}/manifest.json 缺少必填字段 {key!r}")
    if errors:
        return errors

    errors.extend(_check_common_doc_links(root, model_dir, manifest, require_mermaid=True))

    module = str(manifest["module"]).strip()
    tla_path = model_dir / f"{module}.tla"
    if not tla_path.is_file():
        errors.append(f"{rel_model}: 缺少主规格文件 {tla_path.name}")

    spec_cfg = model_dir / str(manifest["spec_cfg"])
    if not spec_cfg.is_file():
        errors.append(f"{rel_model}: 缺少正向配置文件 {spec_cfg.name}")

    mutations = manifest.get("mutations", [])
    if not isinstance(mutations, list) or not mutations:
        errors.append(f"{rel_model}/manifest.json: mutations 不能为空（至少需要 1 条放毒配置验证模型有效）")
    else:
        for idx, mut in enumerate(mutations):
            if not isinstance(mut, dict):
                errors.append(f"{rel_model}/manifest.json: mutations[{idx}] 必须是对象")
                continue
            cfg_name = str(mut.get("cfg", "")).strip()
            exp_inv = str(mut.get("expected_invariant", "")).strip()
            if not cfg_name or not exp_inv:
                errors.append(f"{rel_model}/manifest.json: mutations[{idx}] 必须声明 cfg 与 expected_invariant")
            elif not (model_dir / cfg_name).is_file():
                errors.append(f"{rel_model}: 缺少放毒配置文件 {cfg_name}")

    actions = manifest.get("diagram_actions", [])
    if not isinstance(actions, list) or not actions:
        errors.append(f"{rel_model}/manifest.json: diagram_actions 不能为空")
    elif tla_path.is_file():
        tla_text = tla_path.read_text(encoding="utf-8")
        for action in actions:
            pat = re.compile(ACTION_DEF_RE_TMPL.format(action=re.escape(str(action))), re.MULTILINE)
            if not pat.search(tla_text):
                errors.append(f"{rel_model}/{tla_path.name}: 未找到 diagram_actions 声明的动作定义 {action!r}")
    return errors


def check_z3_docs(root: Path, model_dir: Path, manifest: dict[str, Any]) -> list[str]:
    """校验 Z3 证明模型的文档、源码文件与源码符号双向对齐。"""
    errors: list[str] = []
    rel_model = model_dir.relative_to(root).as_posix()
    for key in ("entry", "design_doc", "source_files", "source_symbols", "proofs", "mutations"):
        if key not in manifest:
            errors.append(f"{rel_model}/manifest.json 缺少必填字段 {key!r}")
    if errors:
        return errors

    errors.extend(_check_common_doc_links(root, model_dir, manifest, require_mermaid=False))

    entry_path = model_dir / str(manifest["entry"]).strip()
    if not entry_path.is_file():
        errors.append(f"{rel_model}: 缺少证明入口脚本 {entry_path.name}")

    source_files = manifest.get("source_files", [])
    if not isinstance(source_files, list) or not source_files:
        errors.append(f"{rel_model}/manifest.json: source_files 不能为空")
    else:
        combined_src = ""
        for sf in source_files:
            p = root / str(sf).strip()
            if not p.is_file():
                errors.append(f"{rel_model}: 关联源码文件不存在: {sf}")
            else:
                combined_src += "\n" + p.read_text(encoding="utf-8")
        symbols = manifest.get("source_symbols", [])
        if not isinstance(symbols, list) or not symbols:
            errors.append(f"{rel_model}/manifest.json: source_symbols 不能为空")
        elif combined_src:
            for sym in symbols:
                if not re.search(rf"\b{re.escape(str(sym))}\b", combined_src):
                    errors.append(
                        f"{rel_model}: 在 {source_files} 中未找到声明的源码符号 {sym!r}（请检查代码是否已重构）"
                    )

    for list_key in ("proofs", "mutations"):
        vals = manifest.get(list_key, [])
        if not isinstance(vals, list) or not vals:
            errors.append(f"{rel_model}/manifest.json: {list_key} 不能为空")
    return errors


def check_model_docs(root: Path, model_dir: Path) -> tuple[dict[str, Any] | None, list[str]]:
    """按 manifest.kind 分发校验单个模型目录的文档/图/源码对齐。"""
    manifest, errors = load_manifest(root, model_dir)
    if errors or manifest is None:
        return None, errors
    if manifest["kind"] == "z3":
        return manifest, check_z3_docs(root, model_dir, manifest)
    return manifest, check_tla_docs(root, model_dir, manifest)


def parse_coverage(output: str) -> dict[str, tuple[int, int]]:
    """解析 TLC `-coverage 1` 输出，返回 action -> (distinct, total)。"""
    result: dict[str, tuple[int, int]] = {}
    for line in output.splitlines():
        m = COVERAGE_RE.match(line.strip())
        if m:
            result[m.group(1)] = (int(m.group(2)), int(m.group(3)))
    return result


def run_tlc(
    jar: Path,
    model_dir: Path,
    tla_file: str,
    cfg_file: str,
    metadir: Path,
    *,
    coverage: bool = False,
    workers: str = "auto",
) -> subprocess.CompletedProcess[str]:
    cmd = [
        "java",
        "-XX:+UseParallelGC",
        "-cp",
        str(jar),
        "tlc2.TLC",
        "-workers",
        workers,
        "-deadlock",
        "-metadir",
        str(metadir),
    ]
    if coverage:
        cmd.extend(["-coverage", "1"])
    cmd.extend(["-config", cfg_file, tla_file])
    return subprocess.run(cmd, cwd=model_dir, capture_output=True, text=True, check=False)


def check_model_tlc(
    root: Path, model_dir: Path, manifest: dict[str, Any], jar: Path
) -> tuple[list[dict[str, Any]], list[str]]:
    """执行 TLA+ 正向全状态穷举 + 动作覆盖率校验 + 放毒回归校验。"""
    records: list[dict[str, Any]] = []
    errors: list[str] = []
    rel_model = model_dir.relative_to(root).as_posix()
    tla_file = f"{manifest['module']}.tla"
    spec_cfg = str(manifest["spec_cfg"])

    with tempfile.TemporaryDirectory(prefix="harness-tlc-") as tmp:
        tmp_path = Path(tmp)

        proc = run_tlc(jar, model_dir, tla_file, spec_cfg, tmp_path / "spec", coverage=True)
        out = proc.stdout + "\n" + proc.stderr
        if proc.returncode != 0 or "Model checking completed. No error has been found." not in out:
            errors.append(f"{rel_model}/{spec_cfg}: 正向模型检验失败 (exit={proc.returncode})\n{out[-1200:]}")
        else:
            cov = parse_coverage(out)
            missing_cov = [a for a in manifest["diagram_actions"] if a not in cov or cov[a][1] <= 0]
            if missing_cov:
                errors.append(f"{rel_model}/{spec_cfg}: 以下动作覆盖率为 0（疑似死分支/条件写死）: {missing_cov}")
            else:
                states_line = next((ln.strip() for ln in out.splitlines() if "states generated" in ln), "")
                records.append(
                    {
                        "model": rel_model,
                        "kind": "tla",
                        "case": spec_cfg,
                        "role": "spec",
                        "detail": f"{states_line}; {len(manifest['diagram_actions'])} actions covered",
                    }
                )

        for idx, mut in enumerate(manifest["mutations"]):
            mut_cfg = str(mut["cfg"])
            exp_inv = str(mut["expected_invariant"])
            mproc = run_tlc(jar, model_dir, tla_file, mut_cfg, tmp_path / f"mut-{idx}", workers="1")
            mout = mproc.stdout + "\n" + mproc.stderr
            expected_msg = f"Error: Invariant {exp_inv} is violated."
            if mproc.returncode == 0 or expected_msg not in mout:
                errors.append(
                    f"{rel_model}/{mut_cfg}: 放毒回归未触发预期不变量违背 ({expected_msg!r}, exit={mproc.returncode})"
                )
            else:
                records.append(
                    {
                        "model": rel_model,
                        "kind": "tla",
                        "case": mut_cfg,
                        "role": "mutation",
                        "detail": f"violated {exp_inv}",
                    }
                )

    return records, errors


def check_model_z3(
    root: Path, model_dir: Path, manifest: dict[str, Any]
) -> tuple[list[dict[str, Any]], list[str]]:
    """动态加载 Z3 模块入口脚本，执行 manifest 声明的全部正向证明与放毒回归。"""
    records: list[dict[str, Any]] = []
    errors: list[str] = []
    rel_model = model_dir.relative_to(root).as_posix()
    entry_path = model_dir / str(manifest["entry"]).strip()
    mod_name = f"harness_formal_z3_{model_dir.name.replace('-', '_')}"
    spec = importlib.util.spec_from_file_location(mod_name, entry_path)
    if spec is None or spec.loader is None:
        return [], [f"{rel_model}: 无法加载 {entry_path.name}"]
    mod = importlib.util.module_from_spec(spec)
    try:
        spec.loader.exec_module(mod)
    except Exception as exc:
        return [], [f"{rel_model}/{entry_path.name} 加载失败: {exc}"]

    proofs = getattr(mod, "PROOFS", None)
    mutations = getattr(mod, "MUTATIONS", None)
    if not isinstance(proofs, dict) or not isinstance(mutations, dict):
        return [], [f"{rel_model}/{entry_path.name}: 必须导出 PROOFS 与 MUTATIONS 字典"]

    want_proofs = set(manifest["proofs"])
    got_proofs = set(proofs.keys())
    if want_proofs != got_proofs:
        errors.append(
            f"{rel_model}: manifest.proofs 与 {entry_path.name} PROOFS 不一致: "
            f"manifest={sorted(want_proofs)}, code={sorted(got_proofs)}"
        )
    want_muts = set(manifest["mutations"])
    got_muts = set(mutations.keys())
    if want_muts != got_muts:
        errors.append(
            f"{rel_model}: manifest.mutations 与 {entry_path.name} MUTATIONS 不一致: "
            f"manifest={sorted(want_muts)}, code={sorted(got_muts)}"
        )
    if errors:
        return [], errors

    for name in manifest["proofs"]:
        ok, detail = proofs[name]()
        if not ok:
            errors.append(f"{rel_model} [PROOF FAIL] {name}: {detail}")
        else:
            records.append({"model": rel_model, "kind": "z3", "case": name, "role": "proof", "detail": str(detail)})

    for name in manifest["mutations"]:
        ok, detail = mutations[name]()
        if not ok:
            errors.append(f"{rel_model} [MUTATION FAIL] {name}: {detail}")
        else:
            records.append(
                {"model": rel_model, "kind": "z3", "case": name, "role": "mutation", "detail": str(detail)}
            )

    return records, errors


def run_formal_check(
    root: Path,
    *,
    kind_filter: str = "all",
    docs_only: bool = False,
    require_tlc: bool = False,
    require_z3: bool = False,
    download_tlc: bool = False,
    tlc_jar_arg: str | None = None,
    as_json: bool = False,
) -> int:
    if not root.is_dir():
        msg = f"根目录不存在: {root}"
        if as_json:
            print(json.dumps({"passed": False, "error": msg}, ensure_ascii=False, indent=2))
        else:
            print(f"ERROR: {msg}", file=sys.stderr)
        return 2

    formal_root = root / "docs" / "formal"
    model_dirs, errors = discover_model_dirs(formal_root)
    tla_models: list[tuple[Path, dict[str, Any]]] = []
    z3_models: list[tuple[Path, dict[str, Any]]] = []
    checked_models: list[dict[str, Any]] = []
    solver_records: list[dict[str, Any]] = []
    skipped_solvers: list[str] = []

    for model_dir in model_dirs:
        rel = model_dir.relative_to(root).as_posix()
        manifest, doc_errs = check_model_docs(root, model_dir)
        if manifest is not None and kind_filter != "all" and manifest["kind"] != kind_filter:
            continue
        if doc_errs:
            errors.extend(doc_errs)
        elif manifest is not None:
            checked_models.append({"model": rel, "kind": manifest["kind"], "design_doc": manifest["design_doc"]})
            if manifest["kind"] == "z3":
                z3_models.append((model_dir, manifest))
            else:
                tla_models.append((model_dir, manifest))

    if not errors and not docs_only:
        if tla_models:
            java_bin = shutil.which("java")
            jar = find_tlc_jar(tlc_jar_arg)
            if jar is None and download_tlc:
                jar = download_tlc_jar(Path.home() / ".cache" / "harness" / "tla2tools.jar")
            if not java_bin or jar is None:
                reason = (
                    "未找到 java"
                    if not java_bin
                    else "未找到 tla2tools.jar（可传 --download-tlc 或设置 TLA2TOOLS_JAR）"
                )
                if require_tlc:
                    errors.append(f"formal-check 需要 TLC 但{reason}")
                else:
                    skipped_solvers.append(f"tlc: {reason}")
            else:
                for model_dir, manifest in tla_models:
                    recs, errs = check_model_tlc(root, model_dir, manifest, jar)
                    solver_records.extend(recs)
                    errors.extend(errs)

        if z3_models:
            try:
                import z3 as _z3  # noqa: F401
            except ImportError:
                reason = "未安装 Python z3-solver（可执行 python3 -m pip install --user z3-solver）"
                if require_z3:
                    errors.append(f"formal-check 需要 Z3 但{reason}")
                else:
                    skipped_solvers.append(f"z3: {reason}")
            else:
                for model_dir, manifest in z3_models:
                    recs, errs = check_model_z3(root, model_dir, manifest)
                    solver_records.extend(recs)
                    errors.extend(errs)

    passed = len(errors) == 0
    if as_json:
        payload = {
            "passed": passed,
            "docs_only": docs_only,
            "kind": kind_filter,
            "models_checked": checked_models,
            "solver_results": solver_records,
            "skipped_solvers": skipped_solvers,
            "errors": errors,
        }
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        for item in checked_models:
            print(f"==> [DOCS OK] ({item['kind']}) {item['model']} <-> {item['design_doc']}")
        for rec in solver_records:
            tag = "放毒" if rec["role"] == "mutation" else "正向"
            print(f"  [PASS] {rec['model']}::{rec['case']} ({tag}: {rec['detail']})")
        for sk in skipped_solvers:
            print(f"SKIP {sk}（文档/图/源码对齐已通过）")
        if errors:
            for err in errors:
                print(f"ERROR: {err}", file=sys.stderr)
        elif not checked_models:
            print("formal-check: docs/formal/ 下暂无模型目录，跳过。")
        else:
            mode = "docs-only" if docs_only else "full"
            print(
                f"formal-check ({mode}): {len(checked_models)} 个模型"
                f"（TLA+={len(tla_models)}, Z3={len(z3_models)}）校验通过。"
            )
    return 0 if passed else 1


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Harness 统一形式化验证门禁（TLA+ & Z3）")
    parser.add_argument("--root", default=".", help="项目根目录（默认当前目录）")
    parser.add_argument("--kind", choices=("all", "tla", "z3"), default="all", help="只运行指定类型的形式化模型")
    parser.add_argument("--docs-only", action="store_true", help="仅校验文档/图/源码符号对齐，不运行 TLC/Z3")
    parser.add_argument("--require-tlc", action="store_true", help="缺少 java 或 tla2tools.jar 时直接失败")
    parser.add_argument("--require-z3", action="store_true", help="缺少 Python z3-solver 时直接失败")
    parser.add_argument("--download-tlc", action="store_true", help="缺失 tla2tools.jar 时自动下载到 ~/.cache/harness/")
    parser.add_argument("--tlc-jar", default=None, help="显式指定 tla2tools.jar 路径")
    parser.add_argument("--json", action="store_true", dest="as_json", help="输出机器可读 JSON 报告")
    args = parser.parse_args(argv)
    return run_formal_check(
        Path(args.root).resolve(),
        kind_filter=args.kind,
        docs_only=args.docs_only,
        require_tlc=args.require_tlc,
        require_z3=args.require_z3,
        download_tlc=args.download_tlc,
        tlc_jar_arg=args.tlc_jar,
        as_json=args.as_json,
    )


if __name__ == "__main__":
    raise SystemExit(main())
