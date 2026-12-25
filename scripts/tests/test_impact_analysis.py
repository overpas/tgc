import contextlib
import importlib.util
import io
import json
import os
import re
from pathlib import Path
import subprocess
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SPEC = importlib.util.spec_from_file_location("impact", _ROOT / "scripts/impact-analysis/impact.py")
impact = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(impact)

SETTINGS = {
    "importance": {
        "I": {"factor": 5, "label": "Security"},
        "II": {"factor": 3, "label": "Architecture"},
        "III": {"factor": 2, "label": "Existing user-facing functionality"},
        "IV": {"factor": 1, "label": "Other code"},
    },
    "kinds": {
        "creation": {"factor": 1.0, "label": "New functionality"},
        "change": {"factor": 0.6, "label": "Update or removal"},
        "refactor": {"factor": 0.1, "label": "Refactoring"},
    },
    "thresholds": {
        "modules": {"medium": 5, "high": 10, "label": "Modules changed"},
        "files": {"medium": 20, "high": 100, "label": "Code files"},
        "lines": {"medium": 1000, "high": 5000, "label": "Code lines"},
        "impact": {"medium": 50, "high": 500, "label": "Impact sum"},
        "dependencies": {"medium": 1, "high": 3, "label": "New dependency groups"},
    },
    "security_floor": {"enabled": True, "importance": "I", "kind": "change", "minimum": "Medium"},
    "anomalies": {"per_lines": 1000, "min": 5, "max": 5},
}

_CONFIG = {
    "impact": {
        "scoring": SETTINGS,
        "paths": {
            "security": {"pattern": "^packages/auth/", "label": "auth"},
            "areas": [["^config/", "build config"]],
            "userFacing": "^packages/ui/",
            "test": "\\.test\\.src$",
            "moduleMarkers": ["package.json"],
            "moduleExclude": "^tools",
        },
        "dependencies": ["tools/deps"],
    }
}
CONFIG = _CONFIG["impact"]
RULES = impact.load_rules(CONFIG)

_DEPS = """#!/bin/sh
echo "$*" > deps-args
echo '[{"name": "left-pad", "version": "1.0.0", "kind": "library", "counted": true, "reason": "new group"}]'
"""


def _run(repo, *args):
    subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True)


def _write(repo, path, text):
    target = Path(repo) / path
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(text)


def _files(*pairs):
    return [{"level": level, "kind": kind} for level, kind in pairs]


class ScoringTest(unittest.TestCase):
    def test_impact_sums_importance_times_kind(self):
        files = _files(("I", "creation"), ("II", "change"), ("IV", "refactor"))

        total, _, _ = impact.score_impact(SETTINGS, files)

        self.assertAlmostEqual(5 + 3 * 0.6 + 0.1, total)

    def test_levels_start_inclusive_at_from(self):
        t = SETTINGS["thresholds"]["files"]

        self.assertEqual(0, impact.threshold_level(SETTINGS, "files", t["medium"] - 1))
        self.assertEqual(1, impact.threshold_level(SETTINGS, "files", t["medium"]))
        self.assertEqual(1, impact.threshold_level(SETTINGS, "files", t["high"] - 1))
        self.assertEqual(2, impact.threshold_level(SETTINGS, "files", t["high"]))

    def test_security_floor_raises_low_impact_to_medium(self):
        _, level, applied = impact.score_impact(SETTINGS, _files(("I", "change")))

        self.assertEqual((1, True), (level, applied))

    def test_security_floor_ignores_other_kinds_and_levels(self):
        for pair in (("I", "creation"), ("I", "refactor"), ("II", "change")):
            _, level, applied = impact.score_impact(SETTINGS, _files(pair))

            self.assertEqual((0, False), (level, applied))

    def test_security_floor_off(self):
        off = json.loads(json.dumps(SETTINGS))
        off["security_floor"]["enabled"] = False

        _, level, _ = impact.score_impact(off, _files(("I", "change")))

        self.assertEqual(0, level)

    def test_overall_raises_one_step_at_most(self):
        self.assertEqual(0, impact.combine(0, 0, 0))
        self.assertEqual(1, impact.combine(0, 1, 0))
        self.assertEqual(1, impact.combine(0, 2, 2))
        self.assertEqual(2, impact.combine(1, 2, 0))
        self.assertEqual(1, impact.combine(1, 0, 0))
        self.assertEqual(2, impact.combine(2, 0, 0))

    def test_anomaly_count_is_clamped(self):
        wide = json.loads(json.dumps(SETTINGS))
        wide["anomalies"] = {"per_lines": 1000, "min": 2, "max": 8}

        self.assertEqual(5, impact.anomaly_count(SETTINGS, 0))
        self.assertEqual(5, impact.anomaly_count(SETTINGS, 100000))
        self.assertEqual(2, impact.anomaly_count(wide, 10))
        self.assertEqual(3, impact.anomaly_count(wide, 2001))
        self.assertEqual(8, impact.anomaly_count(wide, 50000))


def _build_repo(repo):
    _run(repo, "init", "-q", "-b", "main")
    _run(repo, "config", "user.email", "t@example.com")
    _run(repo, "config", "user.name", "t")
    _write(repo, ".agent-kit/config.json", json.dumps(_CONFIG))
    _write(repo, "tools/deps", _DEPS)
    (repo / "tools/deps").chmod(0o755)
    _write(repo, "tools/package.json", "{}")
    _write(repo, "package.json", "{}")
    _write(repo, "packages/auth/package.json", "{}")
    _write(repo, "packages/auth/token.src", "a\n")
    _write(repo, "packages/ui/package.json", "{}")
    _write(repo, "packages/ui/list.src", "a\n")
    _write(repo, "packages/old/package.json", "{}")
    _write(repo, "packages/old/old.src", "old\n")
    _write(repo, "docs/guide.md", "one\n")
    _run(repo, "add", "-A")
    _run(repo, "commit", "-q", "-m", "base")
    _write(repo, "packages/auth/token.src", "b\nc\n")
    _write(repo, "packages/ui/list.src", "b\n")
    _write(repo, "packages/ui/grid.src", "grid\n")
    _write(repo, "packages/ui/grid.test.src", "grid test\n")
    _write(repo, "config/lint.cfg", "lint\n")
    _write(repo, "docs/guide.md", "one\ntwo\n")
    _run(repo, "rm", "-q", "-r", "packages/old")
    _run(repo, "add", "-A")
    _run(repo, "commit", "-q", "-m", "head")


def _collect(repo, out, cwd=None):
    previous = os.getcwd()
    os.chdir(cwd or repo)
    try:
        with contextlib.redirect_stdout(io.StringIO()):
            code = impact.main(["collect", "--base", "HEAD~1", "--head", "HEAD", "--out", str(out)])
    finally:
        os.chdir(previous)
    assert code == 0
    return json.loads((out / "collected.json").read_text())


class CollectTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.repo = Path(self._tmp.name) / "repo"
        self.repo.mkdir()
        _build_repo(self.repo)
        self.out = Path(self._tmp.name) / "out"

    def test_modules_come_from_the_markers_without_the_excluded_ones(self):
        data = _collect(self.repo, self.out)

        self.assertEqual(["packages/auth", "packages/old", "packages/ui"], data["modules"])
        self.assertEqual(["packages/auth", "packages/old", "packages/ui"], data["changed_modules"])

    def test_files_get_the_rules_of_the_config(self):
        data = _collect(self.repo, self.out)
        by_path = {f["path"]: f for f in data["files"]}

        self.assertEqual(("I", "auth"), tuple(by_path["packages/auth/token.src"]["suggestion"][k] for k in ("level", "label")))
        self.assertEqual(("II", "new user-facing"), tuple(by_path["packages/ui/grid.src"]["suggestion"][k] for k in ("level", "label")))
        self.assertEqual(("III", "existing user flow"), tuple(by_path["packages/ui/list.src"]["suggestion"][k] for k in ("level", "label")))
        self.assertEqual(("II", "build config"), tuple(by_path["config/lint.cfg"]["suggestion"][k] for k in ("level", "label")))
        self.assertTrue(by_path["packages/ui/grid.test.src"]["test"])
        self.assertEqual("packages/old", by_path["packages/old/old.src"]["group"])

    def test_docs_are_out_of_files_and_lines(self):
        data = _collect(self.repo, self.out)

        self.assertEqual(7, data["totals"]["files"])
        self.assertEqual(10, data["totals"]["lines"])

    def test_dependencies_come_from_the_port(self):
        data = _collect(self.repo, self.out, cwd=self.repo / "packages")

        self.assertEqual(["left-pad"], [d["name"] for d in data["dependencies"]])
        self.assertEqual("--base HEAD~1 --head HEAD", (self.repo / "deps-args").read_text().strip())

    def test_failed_port_is_an_error(self):
        _write(self.repo, "tools/deps", "#!/bin/sh\necho broken >&2\nexit 1\n")

        with self.assertRaisesRegex(impact.ImpactError, "broken"):
            impact.collect(self.repo, "HEAD~1", "HEAD", CONFIG)


class ModuleMarkerTest(unittest.TestCase):
    def test_a_glob_marker_makes_each_folder_with_a_match_a_module(self):
        rules = impact.load_rules({"paths": {"moduleMarkers": ["*.src"]}})
        names = {"main.src", "cmd/app/main.src", "lib/a/a.src", "lib/a/a_test.src", "lib/a/b/b.src", "docs/guide.md"}

        self.assertEqual(["", "cmd/app", "lib/a", "lib/a/b"], impact.build_dirs(names, rules))

    def test_an_exact_marker_matches_only_its_name(self):
        names = {"packages/ui/package.json", "packages/ui/package.json.bak", "packages/old/other.json"}

        self.assertEqual(["packages/ui"], impact.build_dirs(names, RULES))

    def test_a_code_file_marker_makes_each_package_folder_a_module(self):
        rules = impact.load_rules({"paths": {"moduleMarkers": ["*.src"]}})
        names = {"go.mod", "cmd/tool/main.src", "internal/bot/bot.src", "internal/session/owned/o.src", "e2e/flow_test.src", "README.md"}

        self.assertEqual(
            ["cmd/tool", "e2e", "internal/bot", "internal/session/owned"],
            impact.module_dirs(sorted(impact.unit_dirs(names, rules)), rules),
        )


class ModuleFolderTest(unittest.TestCase):
    NAMES = {"src/features/cart/a.src", "src/features/cart/deep/b.src", "src/features/pay/c.src", "src/core/d.src", "e.src"}

    def test_a_folder_glob_matches_one_folder_per_segment(self):
        rules = impact.load_rules({"paths": {"moduleFolders": ["src/features/*"]}})

        self.assertEqual(["src/features/cart", "src/features/pay"], impact.folder_dirs(self.NAMES, rules))

    def test_markers_and_folders_give_their_union_without_the_excluded_ones(self):
        rules = impact.load_rules({"paths": {
            "moduleMarkers": ["d.src"], "moduleFolders": ["src/features/*/", "src/*"], "moduleExclude": "^src/features$|pay",
        }})

        self.assertEqual(
            ["src/core", "src/features/cart"],
            impact.module_dirs(sorted(impact.unit_dirs(self.NAMES, rules)), rules),
        )


class ModulesCommandTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.repo = Path(self._tmp.name)
        _build_repo(self.repo)
        previous = os.getcwd()
        os.chdir(self.repo)
        self.addCleanup(os.chdir, previous)

    def run_modules(self, *args):
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(io.StringIO()):
            code = impact.main(["modules", *args])
        return code, out.getvalue().splitlines()

    def test_prints_the_modules_of_the_config_at_a_revision(self):
        self.assertEqual((0, ["packages/auth", "packages/old", "packages/ui"]), self.run_modules("--rev", "HEAD~1"))
        self.assertEqual((0, ["packages/auth", "packages/ui"]), self.run_modules())

    def test_given_rules_replace_the_config(self):
        self.assertEqual(
            (0, ["config", "packages/auth", "packages/ui"]),
            self.run_modules("--folder", "packages/*", "--folder", "config", "--exclude", "^tools"),
        )

    def test_a_bad_exclude_regex_is_an_error(self):
        self.assertEqual((2, []), self.run_modules("--folder", "*", "--exclude", "("))


class SuggestTest(unittest.TestCase):
    def test_guideline_files_suggest_level_two(self):
        for path in (".claude/hooks/guard.py", ".claude/settings.json", ".agent-kit/config.json", "AGENTS.md"):
            self.assertEqual("II", impact.suggest(RULES, path, "M", 0)["level"], path)

    def test_renamed_file_with_high_similarity_is_a_refactor(self):
        self.assertEqual("refactor", impact.suggest(RULES, "packages/ui/a.src", "R", 95)["kind"])
        self.assertEqual("change", impact.suggest(RULES, "packages/ui/a.src", "R", 50)["kind"])


def _entry(path, group, added, deleted, level="IV", kind="change", test=False):
    return {
        "path": path, "group": group, "added": added, "deleted": deleted, "status": "M",
        "test": test, "doc": path.endswith(".md"),
        "suggestion": {"level": level, "kind": kind, "label": "x"},
    }


_COLLECTED = {
    "base": "a" * 40,
    "head": "b" * 40,
    "files": [
        _entry("core/low/L.src", "core/low", 5, 5),
        _entry("core/big/One.src", "core/big", 10, 0),
        _entry("core/big/Two.src", "core/big", 30, 0),
        _entry("core/big/TwoTest.src", "core/big", 3, 0, test=True),
        _entry("core/mid/M.src", "core/mid", 1, 1),
    ],
    "modules": ["core/big", "core/low", "core/mid"],
    "changed_modules": ["core/big", "core/low", "core/mid"],
    "totals": {"files": 5, "lines": 50},
    "anomaly_count": 5,
    "dependencies": [
        {"name": "g", "version": "1", "kind": "library", "counted": True, "reason": "new group"},
    ],
}

_JUDGED = {
    "title": "Sample",
    "summary": "A sample change.",
    "files": {
        "core/big/One.src": {"level": "II", "kind": "creation", "label": "new"},
        "core/big/Two.src": {"level": "I", "kind": "creation", "label": "keys"},
        "core/mid/M.src": {"level": "III", "kind": "change", "label": "flow"},
    },
    "anomalies": [{"title": "T", "text": "x", "file": "core/big/Two.src",
                   "snippet": [{"type": "added", "text": "+a</script><!--<script>"}]}],
    "checked": ["a thing"],
    "dependencies": {"g": "Reason"},
}


def _render(directory, judged):
    (directory / "judged.json").write_text(json.dumps(judged))
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        code = impact.main(["render", "--dir", str(directory)])
    return code, out.getvalue(), err.getvalue()


class RenderTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        repo = Path(self._tmp.name) / "repo"
        repo.mkdir()
        _run(repo, "init", "-q", "-b", "main")
        _write(repo, ".agent-kit/config.json", json.dumps(_CONFIG))
        previous = os.getcwd()
        os.chdir(repo)
        self.addCleanup(os.chdir, previous)
        self.dir = Path(self._tmp.name) / "impact"
        self.dir.mkdir()
        (self.dir / "collected.json").write_text(json.dumps(_COLLECTED))

    def test_sorts_modules_and_files_by_descending_score(self):
        code, out, _ = _render(self.dir, _JUDGED)
        data = json.loads((self.dir / "data.json").read_text())
        big = data["groups"][0]

        self.assertEqual(0, code)
        self.assertEqual(["core/big", "core/mid", "core/low"], [m["name"] for m in data["groups"]])
        self.assertEqual(["Two.src", "One.src", "TwoTest.src"], [f["path"].split("/")[-1] for f in big["files"]])
        self.assertEqual([5.0, 3.0, 0.6], [f["score"] for f in big["files"]])
        self.assertEqual(json.loads(out)["overall"], data["overall"])

    def test_without_module_rules_the_modules_part_is_not_defined_and_not_counted(self):
        undefined = dict(_COLLECTED, modules=[], changed_modules=[])
        settings = json.loads(json.dumps(SETTINGS))
        settings["thresholds"]["modules"] = {"medium": 0, "high": 0, "label": "Modules changed"}

        report = impact.build_report(settings, undefined, _JUDGED)

        self.assertEqual({"value": 0, "total": 0, "defined": False, "level": ""}, report["blast"]["modules"])
        self.assertEqual("Low", report["blast"]["level"])

    def test_unjudged_files_use_the_suggestion_and_are_counted(self):
        _render(self.dir, _JUDGED)
        data = json.loads((self.dir / "data.json").read_text())

        self.assertEqual(2, data["unjudged"])

    def test_index_embeds_the_data_and_escapes_script_ends(self):
        _render(self.dir, _JUDGED)
        html = (self.dir / "index.html").read_text()

        self.assertIn('"core/big/Two.src"', html)
        self.assertNotIn("__IMPACT_DATA__", html)
        self.assertNotIn("+a</script>", html)
        self.assertNotIn("<!--<script>", html)
        self.assertNotIn("http://", html.replace("http://www.w3.org", ""))
        self.assertNotIn("https://", html)

    def summary(self, judged):
        code, _, err = _render(self.dir, judged)
        self.assertEqual((0, ""), (code, err))
        return (self.dir / "summary.md").read_text()

    def collect(self, **changes):
        (self.dir / "collected.json").write_text(json.dumps(dict(_COLLECTED, **changes)))

    def test_the_summary_gives_the_impact_section_of_a_pull_request(self):
        text = self.summary(_JUDGED)

        self.assertTrue(text.startswith("## Impact\n\n**Medium** overall, for commit `bbbbbbbb`.\n\n"), text)
        self.assertEqual(
            [
                "- A defect can break: A sample change.",
                "- Blast radius: Low (3 of 3 modules, 5 code files, +49 -6 lines)",
                "- Impact: Low. Most affected: `core/big`, `core/mid`, `core/low`",
                "- New dependencies: Medium (`g` 1)",
                "- Anomalies:",
                "  - T (`core/big/Two.src`)",
                "- Scored by path rules only, not judged: 2 files",
            ],
            text.splitlines()[4:],
        )

    def test_the_summary_says_when_there_is_nothing_to_report(self):
        self.collect(dependencies=[], modules=[], changed_modules=[])

        text = self.summary({"files": {f["path"]: {"level": "IV", "kind": "change"} for f in _COLLECTED["files"]}})

        self.assertIn("- Blast radius: Low (modules not defined, 5 code files, +49 -6 lines)\n", text)
        self.assertIn("- New dependencies: none\n", text)
        self.assertIn("- Anomalies: none\n", text)
        self.assertNotIn("A defect can break", text)
        self.assertNotIn("not judged", text)

    def test_the_text_of_the_analyst_stays_on_one_line_and_is_no_breaking_change_footer(self):
        text = self.summary(dict(
            _JUDGED,
            summary="One.\n\nBREAKING CHANGE: two.",
            anomalies=[{"title": "First\nThis reverts", "text": "x"}],
        ))

        self.assertIn("- A defect can break: One. BREAKING CHANGE two.\n", text)
        self.assertIn("  - First This reverts\n", text)

    def test_levels_are_printed(self):
        _, out, _ = _render(self.dir, _JUDGED)

        self.assertEqual({"overall", "blast", "impact", "dependencies"}, set(json.loads(out)))

    def test_unknown_path_is_an_error(self):
        bad = dict(_JUDGED, files={"core/none/X.src": {"level": "I", "kind": "change"}})

        code, _, err = _render(self.dir, bad)

        self.assertEqual(2, code)
        self.assertIn("core/none/X.src", err)

    def test_unknown_level_and_kind_are_errors(self):
        for entry in ({"level": "V", "kind": "change"}, {"level": "I", "kind": "rewrite"}):
            code, _, err = _render(self.dir, dict(_JUDGED, files={"core/low/L.src": entry}))

            self.assertEqual(2, code)
            self.assertIn("unknown", err)

    def test_malformed_judgments_are_errors(self):
        for bad in (
            dict(_JUDGED, files=["core/low/L.src"]),
            dict(_JUDGED, files={"core/low/L.src": "II"}),
            dict(_JUDGED, anomalies=[{"title": "t", "snippet": ["+a"]}]),
            dict(_JUDGED, anomalies=[{"title": "t", "text": "x", "snippet": [{"type": "added"}]}]),
            dict(_JUDGED, anomalies=[{"title": "t"}]),
            dict(_JUDGED, checked="a note"),
            dict(_JUDGED, title=7),
            dict(_JUDGED, summary=None),
            dict(_JUDGED, anomalies=[{"title": "t", "text": "x", "file": {"x": 1}}]),
        ):
            code, _, err = _render(self.dir, bad)

            self.assertEqual(2, code)
            self.assertIn("judged.json", err)

    def test_collected_without_a_key_is_an_error_that_names_it(self):
        (self.dir / "collected.json").write_text(json.dumps({"base": "a"}))

        code, _, err = _render(self.dir, _JUDGED)

        self.assertEqual(2, code)
        self.assertIn("collected.json", err)

    def test_too_many_anomalies_is_an_error(self):
        many = dict(_JUDGED, anomalies=[{"title": "t", "text": "x"}] * 6)

        code, _, _ = _render(self.dir, many)

        self.assertEqual(2, code)


_REPORT = (_ROOT / "scripts/impact-analysis/report.html").read_text()
_WINDOW_NAMES = ("top", "window", "self", "location", "document", "parent", "frames", "name", "status", "history", "navigator", "length", "origin", "opener", "closed")


def _page_script():
    scripts = re.findall(r"<script>(.*?)</script>", _REPORT, re.DOTALL)
    assert len(scripts) == 1
    return scripts[0].strip()


class ReportTemplateTest(unittest.TestCase):
    def test_the_page_script_is_one_block(self):
        script = _page_script()

        self.assertEqual(("{", "}"), (script[0], script[-1]))

    def test_the_page_script_declares_no_window_property(self):
        declared = re.findall(r"\b(?:const|let|var|function|class)\s+([A-Za-z_$][\w$]*)", _page_script())

        self.assertEqual([], [name for name in declared if name in _WINDOW_NAMES])


if __name__ == "__main__":
    unittest.main()
