import json
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SCRIPT_PATH = REPO_ROOT / "harness" / "scripts" / "check_docs.py"


def run_cli(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(SCRIPT_PATH), *args],
        capture_output=True,
        text=True,
        check=False,
    )


def scaffold_minimal_project(root: Path) -> None:
    """构造一个符合 harness 约定的最小合法项目骨架。"""
    (root / "docs" / "design").mkdir(parents=True, exist_ok=True)
    (root / "docs" / "debugging" / "records").mkdir(parents=True, exist_ok=True)
    (root / "docs" / "evolution" / "reports").mkdir(parents=True, exist_ok=True)

    (root / "CODEBUDDY.md").write_text(
        "# Demo\n\n"
        "- [observability](docs/observability.md)\n"
        "- [debug registry](docs/debugging/registry.md)\n"
        "- [evolution registry](docs/evolution/registry.md)\n"
        "- [auth](docs/design/auth.md#overview)\n"
        "- [external](https://example.com/docs)\n"
        "- [placeholder](docs/design/<module>.md)\n",
        encoding="utf-8",
    )
    (root / "docs" / "observability.md").write_text("# Observability\n", encoding="utf-8")
    (root / "docs" / "design" / "auth.md").write_text(
        "# Auth\n\n"
        "```markdown\n"
        "[ignored in fence](does-not-exist.md)\n"
        "```\n\n"
        "行内代码 `[ignored inline](also-missing.md)` 不应误报。\n",
        encoding="utf-8",
    )
    (root / "docs" / "debugging" / "records" / "2026-01-01-timeout.md").write_text(
        "# Timeout\n", encoding="utf-8"
    )
    (root / "docs" / "debugging" / "registry.md").write_text(
        "# Debug Registry\n\n"
        "| 症状 | 根因 | 记录 |\n"
        "|------|------|------|\n"
        "| 超时 | 连接池满 | [timeout](records/2026-01-01-timeout.md) |\n",
        encoding="utf-8",
    )
    (root / "docs" / "evolution" / "reports" / "2026-w01.md").write_text(
        "# W01 Report\n", encoding="utf-8"
    )
    (root / "docs" / "evolution" / "registry.md").write_text(
        "# Evolution Registry\n\n"
        "| ID | 证据报告 |\n"
        "|----|----------|\n"
        "| EVO-1 | [w01](reports/2026-w01.md) |\n",
        encoding="utf-8",
    )


class TestHarnessCheckDocs:
    """L0 守门器自测：验证断链、孤儿记录、入口泄露、入口膨胀与空扫描保护。"""

    def test_valid_project_passes(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 0, res.stdout + res.stderr

        payload = json.loads(res.stdout)
        assert payload["passed"] is True
        assert payload["violations"] == []
        assert payload["files_checked"] >= 7
        assert payload["links_checked"] >= 6

    def test_broken_link_detected_with_line_number(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        (tmp_path / "docs" / "design" / "auth.md").write_text(
            "# Auth\n\n见 [缺失文档](../missing.md)\n",
            encoding="utf-8",
        )
        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 1

        payload = json.loads(res.stdout)
        assert payload["passed"] is False
        v = next(v for v in payload["violations"] if v["rule_id"] == "docs/broken-link")
        assert v["file"] == "docs/design/auth.md"
        assert v["line"] == 3
        assert v["target"] == "../missing.md"

    def test_orphan_debugging_and_evolution_records_detected(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        (tmp_path / "docs" / "debugging" / "records" / "2026-01-02-unregistered.md").write_text(
            "# Unregistered\n", encoding="utf-8"
        )
        (tmp_path / "docs" / "evolution" / "reports" / "2026-w02.md").write_text(
            "# Unregistered Report\n", encoding="utf-8"
        )

        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 1

        payload = json.loads(res.stdout)
        orphan_files = {
            v["file"] for v in payload["violations"] if v["rule_id"] == "docs/registry-orphan"
        }
        assert orphan_files == {
            "docs/debugging/records/2026-01-02-unregistered.md",
            "docs/evolution/reports/2026-w02.md",
        }

    def test_entry_leaking_single_record_detected(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        entry = tmp_path / "CODEBUDDY.md"
        entry.write_text(
            entry.read_text(encoding="utf-8")
            + "\n- [bad leak](docs/debugging/records/2026-01-01-timeout.md)\n",
            encoding="utf-8",
        )

        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 1

        payload = json.loads(res.stdout)
        v = next(v for v in payload["violations"] if v["rule_id"] == "docs/entry-leaks-record")
        assert v["file"] == "CODEBUDDY.md"

    def test_entry_bloat_boundary_and_disable(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        entry = tmp_path / "CODEBUDDY.md"
        entry.write_text("\n".join(f"line {i}" for i in range(21)) + "\n", encoding="utf-8")

        res_fail = run_cli(str(tmp_path), "--max-entry-lines", "20", "--json")
        assert res_fail.returncode == 1
        payload = json.loads(res_fail.stdout)
        assert any(v["rule_id"] == "docs/entry-bloat" for v in payload["violations"])

        res_ok = run_cli(str(tmp_path), "--max-entry-lines", "21", "--json")
        assert res_ok.returncode == 0

        res_disabled = run_cli(str(tmp_path), "--max-entry-lines", "0", "--json")
        assert res_disabled.returncode == 0

    def test_zero_file_guard_returns_exit_2(self, tmp_path: Path):
        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 2
        payload = json.loads(res.stdout)
        assert payload["passed"] is False
        assert "空扫描保护" in payload["error"]

    def test_backtick_brace_expansion_passes_and_catches_missing(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        svc_dir = tmp_path / "services" / "lobby" / "internal" / "service" / "social"
        svc_dir.mkdir(parents=True, exist_ok=True)
        (svc_dir / "party.go").write_text("package social\n", encoding="utf-8")
        (svc_dir / "privacy.go").write_text("package social\n", encoding="utf-8")

        (tmp_path / "docs" / "design" / "auth.md").write_text(
            "# Auth\n\n"
            "有效展开：`services/lobby/internal/service/social/{party,privacy}.go`\n"
            "带行号：`services/lobby/internal/service/social/party.go:12`\n"
            "带锚点：`services/lobby/internal/service/social/privacy.go#L1-L5`\n"
            "占位符忽略：`services/{svc}/main.go`、`docs/design/<module>.md`、`path/to/file.ts`、`party.go`\n",
            encoding="utf-8",
        )
        res_ok = run_cli(str(tmp_path), "--json")
        assert res_ok.returncode == 0, res_ok.stdout + res_ok.stderr
        ok_payload = json.loads(res_ok.stdout)
        assert ok_payload["backtick_paths_checked"] == 4

        (tmp_path / "docs" / "design" / "auth.md").write_text(
            "# Auth\n\n"
            "重构漏改：`services/lobby/internal/service/social/{party,convert}.go`\n"
            "单路径失效：`services/lobby/internal/service/social/deleted.go`\n",
            encoding="utf-8",
        )
        res_fail = run_cli(str(tmp_path), "--json")
        assert res_fail.returncode == 1
        fail_payload = json.loads(res_fail.stdout)
        broken = [v for v in fail_payload["violations"] if v["rule_id"] == "docs/broken-backtick-path"]
        assert {v["target"] for v in broken} == {
            "services/lobby/internal/service/social/convert.go",
            "services/lobby/internal/service/social/deleted.go",
        }
        assert any("展开项" in v["message"] for v in broken)

        res_disabled = run_cli(str(tmp_path), "--no-backtick-paths", "--json")
        assert res_disabled.returncode == 0

    def test_backtick_path_skips_historical_snapshots_and_fences(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        (tmp_path / "services" / "demo").mkdir(parents=True, exist_ok=True)
        (tmp_path / "docs" / "debugging" / "records" / "2026-01-01-timeout.md").write_text(
            "# Timeout\n\n历史文件：`services/demo/{old,gone}.go`\n",
            encoding="utf-8",
        )
        (tmp_path / "docs" / "evolution" / "reports" / "2026-w01.md").write_text(
            "# W01\n\n历史引用：`services/demo/deleted.go`\n",
            encoding="utf-8",
        )
        (tmp_path / "docs" / "design" / "auth.md").write_text(
            "# Auth\n\n```text\n`services/demo/{missing1,missing2}.go`\n```\n",
            encoding="utf-8",
        )
        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 0, res.stdout + res.stderr

    def test_backtick_brace_edge_cases_handled_safely(self, tmp_path: Path):
        scaffold_minimal_project(tmp_path)
        for sub in ("a", "b"):
            d = tmp_path / "services" / sub
            d.mkdir(parents=True, exist_ok=True)
            (d / "x.go").write_text("package p\n", encoding="utf-8")
            (d / "y.go").write_text("package p\n", encoding="utf-8")

        (tmp_path / "docs" / "design" / "auth.md").write_text(
            "# Auth\n\n"
            "多组展开：`services/{a,b}/{x,y}.go`\n"
            "边界忽略：`services/{a,}/x.go`、`services/{a,{b,c}}/x.go`、`services/{a,b/x.go`、"
            "`https://example.com/services/missing.go`、`services/../missing.go`、"
            "`services/{1,2}/{1,2}/{1,2}/{1,2}/{1,2}/{1,2}/{1,2}.go`\n",
            encoding="utf-8",
        )
        res = run_cli(str(tmp_path), "--json")
        assert res.returncode == 0, res.stdout + res.stderr
        payload = json.loads(res.stdout)
        assert payload["backtick_paths_checked"] == 4
