import importlib.util
import json
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPT_PATH = REPO_ROOT / "harness" / "scripts" / "formal_check.py"


def load_module():
    spec = importlib.util.spec_from_file_location("harness_formal_check", SCRIPT_PATH)
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def run_cli(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(SCRIPT_PATH), *args],
        capture_output=True,
        text=True,
        check=False,
    )


def scaffold_valid_tla_and_z3(root: Path) -> None:
    """构造同时包含合法 TLA+ 与 Z3 模型的最小项目树。"""
    (root / "docs" / "design").mkdir(parents=True, exist_ok=True)
    (root / "docs" / "formal" / "lock-protocol").mkdir(parents=True, exist_ok=True)
    (root / "docs" / "formal" / "rbac-rules").mkdir(parents=True, exist_ok=True)
    (root / "src").mkdir(parents=True, exist_ok=True)

    (root / "docs" / "design" / "lock.md").write_text(
        "# Lock Protocol\n\n"
        "## 状态图\n\n"
        "```mermaid\nstateDiagram-v2\n  Idle --> Held\n```\n\n"
        "形式化模型见 [lock-protocol](../formal/lock-protocol/README.md)。\n",
        encoding="utf-8",
    )
    (root / "docs" / "formal" / "lock-protocol" / "README.md").write_text(
        "# Lock Protocol Formal Model\n\n对准 [lock.md](../../design/lock.md)。\n",
        encoding="utf-8",
    )
    (root / "docs" / "formal" / "lock-protocol" / "Lock.tla").write_text(
        "---- MODULE Lock ----\nAcquire == TRUE\nRelease == TRUE\n====\n",
        encoding="utf-8",
    )
    (root / "docs" / "formal" / "lock-protocol" / "Lock.cfg").write_text(
        "SPECIFICATION Spec\n", encoding="utf-8"
    )
    (root / "docs" / "formal" / "lock-protocol" / "Bug1_DoubleAcquire.cfg").write_text(
        "SPECIFICATION Spec\n", encoding="utf-8"
    )
    (root / "docs" / "formal" / "lock-protocol" / "manifest.json").write_text(
        json.dumps(
            {
                "kind": "tla",
                "module": "Lock",
                "design_doc": "docs/design/lock.md",
                "diagram_anchor": "## 状态图",
                "diagram_actions": ["Acquire", "Release"],
                "spec_cfg": "Lock.cfg",
                "mutations": [
                    {
                        "cfg": "Bug1_DoubleAcquire.cfg",
                        "expected_invariant": "MutualExclusion",
                    }
                ],
            }
        ),
        encoding="utf-8",
    )

    (root / "docs" / "design" / "rbac.md").write_text(
        "# RBAC\n\n形式化证明见 [rbac-rules](../formal/rbac-rules/README.md)。\n",
        encoding="utf-8",
    )
    (root / "src" / "rbac.py").write_text(
        "def can_grant(actor, target):\n    return False\n", encoding="utf-8"
    )
    (root / "docs" / "formal" / "rbac-rules" / "README.md").write_text(
        "# RBAC Z3 Proofs\n\n关联 [rbac.md](../../design/rbac.md)。\n",
        encoding="utf-8",
    )
    (root / "docs" / "formal" / "rbac-rules" / "verify.py").write_text(
        "PROOFS = {'no_escalation': lambda: (True, 'UNSAT')}\n"
        "MUTATIONS = {'drop_guard': lambda: (True, 'SAT counterexample')}\n",
        encoding="utf-8",
    )
    (root / "docs" / "formal" / "rbac-rules" / "manifest.json").write_text(
        json.dumps(
            {
                "kind": "z3",
                "entry": "verify.py",
                "design_doc": "docs/design/rbac.md",
                "source_files": ["src/rbac.py"],
                "source_symbols": ["can_grant"],
                "proofs": ["no_escalation"],
                "mutations": ["drop_guard"],
            }
        ),
        encoding="utf-8",
    )


class TestHarnessFormalCheck:
    """形式化验证门禁自测：覆盖文档/图/源码双向对齐、孤立目录、覆盖率解析与正反双验。"""

    def test_valid_tla_and_z3_docs_only_passes(self, tmp_path: Path):
        scaffold_valid_tla_and_z3(tmp_path)
        res = run_cli("--root", str(tmp_path), "--docs-only", "--json")
        assert res.returncode == 0, res.stdout + res.stderr

        payload = json.loads(res.stdout)
        assert payload["passed"] is True
        assert payload["errors"] == []
        assert len(payload["models_checked"]) == 2

    def test_tla_detects_missing_mermaid_backlink_readme_and_action(self, tmp_path: Path):
        scaffold_valid_tla_and_z3(tmp_path)
        (tmp_path / "docs" / "design" / "lock.md").write_text(
            "# Lock\n\n## 状态图\n纯文本无图且无回链\n", encoding="utf-8"
        )
        (tmp_path / "docs" / "formal" / "lock-protocol" / "README.md").write_text(
            "# Missing design link\n", encoding="utf-8"
        )
        (tmp_path / "docs" / "formal" / "lock-protocol" / "Lock.tla").write_text(
            "---- MODULE Lock ----\nAcquire == TRUE\n====\n", encoding="utf-8"
        )

        res = run_cli("--root", str(tmp_path), "--kind", "tla", "--docs-only", "--json")
        assert res.returncode == 1
        joined = "\n".join(json.loads(res.stdout)["errors"])
        assert "Mermaid" in joined
        assert "双向关联" in joined
        assert "README.md" in joined
        assert "Release" in joined

    def test_z3_detects_renamed_source_symbol_and_missing_backlink(self, tmp_path: Path):
        scaffold_valid_tla_and_z3(tmp_path)
        (tmp_path / "docs" / "design" / "rbac.md").write_text("# RBAC no backlink\n", encoding="utf-8")
        (tmp_path / "src" / "rbac.py").write_text("def renamed_fn(): pass\n", encoding="utf-8")

        res = run_cli("--root", str(tmp_path), "--kind", "z3", "--docs-only", "--json")
        assert res.returncode == 1
        joined = "\n".join(json.loads(res.stdout)["errors"])
        assert "双向关联" in joined
        assert "can_grant" in joined

    def test_detects_orphan_dir_without_manifest(self, tmp_path: Path):
        (tmp_path / "docs" / "formal" / "orphan-model").mkdir(parents=True)
        res = run_cli("--root", str(tmp_path), "--docs-only", "--json")
        assert res.returncode == 1
        joined = "\n".join(json.loads(res.stdout)["errors"])
        assert "manifest.json" in joined

    def test_z3_runner_verifies_proofs_mutations_and_key_drift(self, tmp_path: Path):
        scaffold_valid_tla_and_z3(tmp_path)
        mod = load_module()
        model_dir = tmp_path / "docs" / "formal" / "rbac-rules"
        manifest, errs = mod.check_model_docs(tmp_path, model_dir)
        assert errs == [] and manifest is not None

        records, run_errs = mod.check_model_z3(tmp_path, model_dir, manifest)
        assert run_errs == []
        assert len(records) == 2

        # 制造 manifest 与 verify.py 键集漂移，必须失败
        (model_dir / "verify.py").write_text(
            "PROOFS = {}\nMUTATIONS = {'drop_guard': lambda: (True, 'SAT')}\n",
            encoding="utf-8",
        )
        _, drift_errs = mod.check_model_z3(tmp_path, model_dir, manifest)
        assert any("PROOFS 不一致" in e for e in drift_errs)

        # 放毒回归返回 False，必须失败
        (model_dir / "verify.py").write_text(
            "PROOFS = {'no_escalation': lambda: (True, 'UNSAT')}\n"
            "MUTATIONS = {'drop_guard': lambda: (False, 'mutation did not trigger SAT')}\n",
            encoding="utf-8",
        )
        _, mut_errs = mod.check_model_z3(tmp_path, model_dir, manifest)
        assert any("MUTATION FAIL" in e for e in mut_errs)

    def test_parse_coverage_and_missing_root_exit_2(self, tmp_path: Path):
        mod = load_module()
        sample = (
            "<Init line 10, col 1 to line 10, col 4 of module M>: 1:1\n"
            "<Acquire line 20, col 1 to line 20, col 7 of module M>: 12:48\n"
            "<DeadAction line 30, col 1 to line 30, col 10 of module M>: 0:0\n"
        )
        cov = mod.parse_coverage(sample)
        assert cov["Acquire"] == (12, 48)
        assert cov["DeadAction"] == (0, 0)

        res = run_cli("--root", str(tmp_path / "does-not-exist"), "--json")
        assert res.returncode == 2
