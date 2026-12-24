import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_GUARD = Path(__file__).resolve().parents[2] / ".claude/hooks/issue-loop-guard.py"


class SessionOfferTest(unittest.TestCase):
    def test_only_an_offer_on_own_initiative_is_denied(self):
        for initiation, denied in (("own_initiative", True), ("offer", False), ("user_asked", False)):
            with self.subTest(initiation):
                event = {"tool_name": "mcp__ccd_session__start_session", "tool_input": {"initiation": initiation}}

                result = subprocess.run(
                    [sys.executable, str(_GUARD)], input=json.dumps(event), capture_output=True, text=True, check=True
                )

                self.assertEqual('"permissionDecision": "deny"' in result.stdout, denied)


class ApprovalTest(unittest.TestCase):
    def test_only_a_command_that_approves_an_issue_is_denied(self):
        cases = (
            ("gh issue comment 36 --body /handle", True),
            ("gh issue comment 36 --body='/handle '", True),
            ("gh issue comment 36 -b/handle", True),
            ("cd x && /opt/homebrew/bin/gh issue comment 36 -b '/handle'", True),
            ("echo /handle | gh issue comment 36 -F -", True),
            ("gh issue comment 36 -F - <<'E'\n/handle\nE", True),
            ("gh issue comment 36 --body-file handle.txt", True),
            ("gh api repos/o/r/issues/36/comments -f body=/handle", True),
            ("gh api repos/o/r/issues/36/comments -F body=@handle.txt", True),
            ("gh issue edit 36 --add-label agent:ready", True),
            ("gh issue edit 36 --add-label=bug,agent:ready", True),
            ("gh issue create --title x --label agent:ready", True),
            ("gh api repos/o/r/issues/36/labels -f 'labels[]=agent:ready'", True),
            ("gh issue comment 36 --body 'Answer, then comment /handle.'", False),
            ("gh issue comment 36 --body-file answer.txt", False),
            ("gh issue edit 36 --remove-label agent:ready --add-label bug", False),
            ("gh issue list --label agent:ready", False),
            ("gh issue create --title x --body 'It waits for agent:ready'", False),
            ("gh api repos/o/r/issues?labels=agent:ready", False),
            ("grep -rn /handle scripts", False),
        )
        for command, denied in cases:
            with self.subTest(command), tempfile.TemporaryDirectory() as folder:
                (Path(folder) / "handle.txt").write_text("/handle\n", encoding="utf-8")
                (Path(folder) / "answer.txt").write_text("Comment /handle after the answer.\n", encoding="utf-8")
                event = {"tool_name": "Bash", "tool_input": {"command": command}, "cwd": folder}

                result = subprocess.run(
                    [sys.executable, str(_GUARD)], input=json.dumps(event), capture_output=True, text=True, check=True
                )

                self.assertEqual('"permissionDecision": "deny"' in result.stdout, denied)


if __name__ == "__main__":
    unittest.main()
