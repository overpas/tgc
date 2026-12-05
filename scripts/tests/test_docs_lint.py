import contextlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_LINT = Path(__file__).resolve().parents[2] / "scripts/docs-lint.py"


@contextlib.contextmanager
def _repo():
    with tempfile.TemporaryDirectory() as directory:
        root = Path(directory).resolve()
        subprocess.run(["git", "init", "-q", str(root)], check=True)
        sources = root / "src"
        sources.mkdir()
        for name in ("AccountStore.src", "AccountStoreTest.src", "main.src", "Ignored.txt"):
            (sources / name).write_text("\n", encoding="utf-8")
        (root / ".agent-kit").mkdir()
        (root / ".agent-kit/config.json").write_text(json.dumps({"docs": {"codeSuffixes": [".src"], "modulePattern": "^@[a-z]+/[a-z-]+$"}}), encoding="utf-8")
        subprocess.run(["git", "-C", str(root), "add", "."], check=True)
        yield root


def _lint(root, text, staged=False):
    doc = root / "doc.md"
    doc.write_text(text, encoding="utf-8")
    arguments = []
    if staged:
        subprocess.run(["git", "-C", str(root), "add", "doc.md"], check=True)
    else:
        arguments = [str(doc)]
    completed = subprocess.run(
        [sys.executable, str(_LINT), *arguments], cwd=root, capture_output=True, text=True, timeout=60, check=True
    )
    return completed.stdout


class DocsLintTest(unittest.TestCase):
    def test_flags_a_class_name_of_the_code(self):
        with _repo() as root:
            self.assertIn("[code-name] AccountStore", _lint(root, "The `AccountStore` keeps the list.\n"))

    def test_flags_incidental_state(self):
        with _repo() as root:
            output = _lint(root, "The scheduler has four calls and currently uses 2.6.5.\n")
            self.assertIn("[count] four calls", output)
            self.assertIn("[now] currently", output)
            self.assertIn("[version] 2.6.5", output)

    def test_an_ip_address_is_not_a_version(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, "The host is 127.0.0.1 and the guest 10.0.2.2.\n"))

    def test_flags_transcript_residue(self):
        with _repo() as root:
            self.assertIn("[transcript] the user objected", _lint(root, "In 2026 the user objected to it.\n"))

    def test_flags_a_rule_without_a_reason(self):
        with _repo() as root:
            self.assertIn("doc.md:1: [no-reason]", _lint(root, "- Never run two devices.\n"))

    def test_reason_on_a_continuation_line_counts(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, "- Never run two devices\n  because the RAM is too small.\n"))

    def test_ignores_code_blocks(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, "```\nNever `AccountStore` 1.2.3\n```\n"))

    def test_lints_staged_markdown_without_arguments(self):
        with _repo() as root:
            self.assertIn("doc.md:1: [now] today", _lint(root, "It works today.\n", staged=True))

    def test_lints_the_staged_text_not_the_working_tree(self):
        with _repo() as root:
            _lint(root, "It works today.\n", staged=True)
            (root / "doc.md").write_text("It works.\n", encoding="utf-8")
            output = subprocess.run([sys.executable, str(_LINT)], cwd=root, capture_output=True, text=True, check=True).stdout
            self.assertIn("[now] today", output)

    def test_a_project_skips_the_staged_kit_files_and_the_kit_block(self):
        with _repo() as root:
            (root / ".agent-kit/manifest.json").write_text(json.dumps({"files": {"kit.md": "digest"}}), encoding="utf-8")
            (root / "kit.md").write_text("It works today.\n", encoding="utf-8")
            (root / "AGENTS.md").write_text("<!-- agent-kit:begin -->\nIt works today.\n<!-- agent-kit:end -->\n\nIt fails today.\n", encoding="utf-8")
            subprocess.run(["git", "-C", str(root), "add", "kit.md", "AGENTS.md"], check=True)

            output = subprocess.run([sys.executable, str(_LINT)], cwd=root, capture_output=True, text=True, check=True).stdout

            self.assertEqual("AGENTS.md:5: [now] today\n", output)

    def test_flags_module_paths_and_names_inside_code_with_spaces(self):
        with _repo() as root:
            output = _lint(root, "The `@core/sync` module has `AccountStore.load(id): Result<Unit>`.\n")
            self.assertIn("[code-name] @core/sync", output)
            self.assertIn("[code-name] AccountStore", output)

    def test_files_without_a_code_suffix_give_no_code_names(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, "The `Ignored` file stays.\n"))

    def test_a_project_without_docs_rules_flags_no_code_names(self):
        with _repo() as root:
            (root / ".agent-kit/config.json").write_text("{}", encoding="utf-8")
            self.assertEqual("", _lint(root, "The `@core/sync` module has `AccountStore`.\n"))

    def test_lower_case_words_and_quoted_words_are_not_flagged(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, 'The `main` entry flags the word "currently".\n'))

    def test_a_colon_is_not_a_reason(self):
        with _repo() as root:
            self.assertIn("[no-reason]", _lint(root, "- Never do this: run two devices.\n"))

    def test_an_existing_check_is_not_a_code_name(self):
        with _repo() as root:
            self.assertEqual("", _lint(root, "- A rule. Source: user.\n  Enforced by: `AccountStoreTest`.\n"))

    def test_flags_a_check_that_does_not_exist(self):
        with _repo() as root:
            self.assertIn("[enforced-by] MissingTest", _lint(root, "- A rule. Source: user. Enforced by: `MissingTest`.\n"))

    def test_flags_a_source_that_is_not_permitted(self):
        with _repo() as root:
            self.assertIn("[source] assumed", _lint(root, "- A rule. Source: assumed.\n"))

    def test_flags_a_broken_relative_link(self):
        with _repo() as root:
            output = _lint(root, "See [this](missing.md), [that](src/main.src) and [web](https://example.com).\n")
            self.assertEqual("doc.md:1: [link] missing.md", output.strip().split(str(root) + "/")[-1])


if __name__ == "__main__":
    unittest.main()
