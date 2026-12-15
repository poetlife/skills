"""Verify all Go reference examples under harness/examples/ compile and pass tests."""

from __future__ import annotations

import shutil
import subprocess
from pathlib import Path

import pytest

REPO_ROOT = Path(__file__).resolve().parent.parent
EXAMPLES_DIR = REPO_ROOT / "harness" / "examples"


def _go_example_dirs() -> list[Path]:
    if not EXAMPLES_DIR.is_dir():
        return []
    return sorted(p for p in EXAMPLES_DIR.iterdir() if p.is_dir() and (p / "go.mod").is_file())


@pytest.mark.skipif(shutil.which("go") is None, reason="go toolchain not installed")
@pytest.mark.parametrize("example_dir", _go_example_dirs(), ids=lambda p: p.name)
def test_go_example_builds_and_passes(example_dir: Path) -> None:
    vet = subprocess.run(
        ["go", "vet", "./..."],
        cwd=example_dir,
        capture_output=True,
        text=True,
        check=False,
    )
    assert vet.returncode == 0, f"go vet failed in {example_dir.name}:\n{vet.stdout}\n{vet.stderr}"

    test = subprocess.run(
        ["go", "test", "./..."],
        cwd=example_dir,
        capture_output=True,
        text=True,
        check=False,
    )
    assert test.returncode == 0, f"go test failed in {example_dir.name}:\n{test.stdout}\n{test.stderr}"


@pytest.mark.skipif(shutil.which("go") is None, reason="go toolchain not installed")
def test_go_projcheck_passes_on_go_service_arch() -> None:
    projcheck_dir = EXAMPLES_DIR / "go-projcheck"
    arch_dir = EXAMPLES_DIR / "go-service-arch"
    assert projcheck_dir.is_dir() and arch_dir.is_dir()

    res = subprocess.run(
        ["go", "run", ".", "-root", str(arch_dir)],
        cwd=projcheck_dir,
        capture_output=True,
        text=True,
        check=False,
    )
    assert res.returncode == 0, f"go-projcheck flagged go-service-arch:\n{res.stdout}\n{res.stderr}"
