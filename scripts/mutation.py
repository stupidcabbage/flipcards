#!/usr/bin/env python3
"""Run targeted business mutations in an isolated copy against real PostgreSQL."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
RULES = "internal/study/study.go"
SERVICE = "internal/study/service.go"
SQL = "internal/postgres/store.go"
MUTATIONS = [
    ("accept empty card side", RULES, 'return s != "" && utf8', 'return utf8'),
    ("shorten input limit", RULES, "<= 500", "<= 4"),
    ("ignore case normalization", RULES, "strings.ToLower(spaces(s))", "spaces(s)"),
    ("ignore ё normalization", RULES, '"ё", "е"', '"ё", "ё"'),
    ("accept empty answers", RULES, 'guess != "" && guess == normalize(option)', 'guess == "" || guess == normalize(option)'),
    ("ignore alternate answers", RULES, 'strings.Split(expected, ";")', '[]string{expected}'),
    ("reverse English prompt", RULES, "return c.English, nil", "return c.Russian, nil"),
    ("skip first interval", RULES, "min(p.Level, len(days)-1)", "min(p.Level+1, len(days)-1)"),
    ("shorten retention cap", RULES, "60, 90", "60, 75"),
    ("shorten error cooldown", RULES, "10 * time.Minute", "9 * time.Minute"),
    ("accept stale revisions", SERVICE, "progress.Revision != revision || ", ""),
    ("accept reviews before due", SERVICE, " || progress.Due.After(now)", ""),
    ("include future cards", SQL, "AND p.due <= $2", "AND p.due <= $2 + interval '1 day'"),
    ("exclude cards due now", SQL, "AND p.due <= $2", "AND p.due < $2"),
    ("reverse queue tie-break", SQL, "ORDER BY p.due,p.card_id LIMIT", "ORDER BY p.due,p.card_id DESC LIMIT"),
    ("reverse due order", SQL, "ORDER BY p.due,p.card_id", "ORDER BY p.due DESC,p.card_id"),
    ("allow concurrent overwrite", SQL, " AND revision=$5-1", ""),
]


def run_tests(workspace: Path) -> subprocess.CompletedProcess:
    return subprocess.run(
        ["go", "test", "-count=1", "./internal/study", "./internal/postgres"],
        cwd=workspace, capture_output=True, text=True, timeout=90,
    )


def main() -> None:
    if not os.environ.get("TEST_DATABASE_URL"):
        raise SystemExit("Set TEST_DATABASE_URL to an isolated PostgreSQL test database")
    with tempfile.TemporaryDirectory(prefix="flipcards-mutation-") as directory:
        workspace = Path(directory)
        shutil.copytree(ROOT / "internal", workspace / "internal")
        for filename in ("go.mod", "go.sum"):
            shutil.copyfile(ROOT / filename, workspace / filename)
        baseline = run_tests(workspace)
        if baseline.returncode:
            raise SystemExit(baseline.stdout + baseline.stderr)
        killed = 0
        for label, relative, original, changed in MUTATIONS:
            path = workspace / relative
            source = path.read_text()
            if source.count(original) != 1:
                raise SystemExit(f"Update selector for mutation {label!r}")
            path.write_text(source.replace(original, changed, 1))
            try:
                result = run_tests(workspace)
            finally:
                path.write_text(source)
            if result.returncode and "--- FAIL: Test" in result.stdout and not result.stderr.strip():
                killed += 1
                print(f"KILLED   {label}", flush=True)
            elif result.returncode:
                raise SystemExit(f"Invalid mutant {label!r}\n{result.stdout}{result.stderr}")
            else:
                print(f"SURVIVED {label}", flush=True)
        print(f"{killed}/{len(MUTATIONS)} mutants killed")
        if killed != len(MUTATIONS):
            raise SystemExit(1)


if __name__ == "__main__":
    main()
