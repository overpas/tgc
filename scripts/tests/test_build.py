import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


_WORKFLOW = Path(__file__).resolve().parents[2] / ".claude/workflows/build.js"
_BASE = "4fef0451"
_HARNESS = """
import { readFileSync } from 'node:fs'
const [scriptPath, scenarioPath] = process.argv.slice(2)
const source = readFileSync(scriptPath, 'utf8').replace('export const meta', 'const meta')
const scenario = JSON.parse(readFileSync(scenarioPath, 'utf8'))
const calls = []
const agent = async (prompt, options) => {
  calls.push({ agentType: options.agentType, schema: options.schema, label: options.label, phase: options.phase, prompt })
  const queue = scenario.responses[options.agentType] ?? []
  if (!queue.length) throw new Error(`no response left for ${options.agentType}`)
  return queue.shift()
}
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor
const parallel = thunks => Promise.all(thunks.map(thunk => thunk().catch(() => null)))
const run = new AsyncFunction('args', 'agent', 'parallel', 'log', 'phase', source)
const result = await run(scenario.args, agent, parallel, () => {}, () => {})
console.log(JSON.stringify({ result, calls }))
"""


def _args(**overrides):
    value = {
        "slug": "otp-search",
        "branch": "otp-search",
        "featureDir": "docs/features/otp-search",
        "baseSha": _BASE,
        "plan": "1. Add the search field.",
        "artifacts": {"businessSpec": "docs/features/otp-search/business-spec.md"},
        "gates": ["lint", "integrity", "unit"],
        "allowProtected": [],
        "ui": "added",
        "demo": {"platforms": ["phone"], "spec": "Show the search flow."},
    }
    value.update(overrides)
    return value


def _work(blockers=(), disputes=None):
    return {
        "summary": "Added the search field.",
        "commits": ["abc1234 Add the search field"],
        "blockers": list(blockers),
        "disputes": [{"id": key, "reason": reason} for key, reason in (disputes or {}).items()],
    }


def _verification(run, failing=None, missing=(), environment=None, added_lines=400):
    failing = failing or {}
    gates = []
    for gate in ("integrity", "lint", "unit"):
        if gate in missing:
            continue
        if gate == environment:
            gates.append({"id": gate, "status": "env-error", "exitCode": None, "log": None, "fingerprint": "", "excerpt": "no device"})
        elif gate in failing:
            gates.append({"id": gate, "status": "fail", "exitCode": 1, "log": f"build/{gate}.log", "fingerprint": failing[gate], "excerpt": f"{gate} broke"})
        else:
            gates.append({"id": gate, "status": "pass", "exitCode": 0, "log": f"build/{gate}.log", "fingerprint": "", "excerpt": ""})
    return {"status": "done", "run": run, "base": _BASE + "0" * 32, "head": "feedface", "addedLines": added_lines, "gates": gates}


def _review(*severities, standpoint="intent", earlier=None, notes=()):
    findings = [
        {"standpoint": standpoint, "severity": severity, "file": "search.src", "line": 3, "problem": f"{severity} problem", "change": "fix it"}
        for severity in severities
    ]
    if earlier is not None:
        findings[0]["earlier"] = earlier
    return {"findings": findings, "notes": list(notes)}


def _build(rounds, code=None, architecture=None, work=None, **verification):
    return {
        "coder": work or [_work() for _ in range(rounds)],
        "verifier": [_verification(f"r{index + 1}a1", **verification) for index in range(rounds)],
        "code-reviewer": code or [_review() for _ in range(rounds)],
        "architecture-reviewer": architecture or [_review() for _ in range(rounds)],
        "demo": [_demo()],
    }


def _prompts(calls, agent_type):
    return [call["prompt"] for call in calls if call["agentType"] == agent_type]


def _demo(*defects):
    return {
        "path": "/repo/.demos/otp-search/index.html",
        "media": ["after-search.mp4"],
        "highlights": ["Search"],
        "defects": [{"evidence": "after-search.mp4 shows it", "file": "strings.xml", "line": 7, "problem": defect, "change": "fix it"} for defect in defects],
        "problems": [],
    }


def _impact():
    return {
        "path": "build/impact-analysis/otp-search/index.html",
        "overall": "Medium", "blast": "Medium", "impact": "Medium", "dependencies": "Low",
        "anomalies": 2,
        "problems": [],
    }


def _run(args, responses):
    responses = {"impact-analyst": [_impact()], **responses}
    with tempfile.TemporaryDirectory() as directory:
        harness = Path(directory) / "harness.mjs"
        harness.write_text(_HARNESS, encoding="utf-8")
        scenario = Path(directory) / "scenario.json"
        scenario.write_text(json.dumps({"args": args, "responses": responses}), encoding="utf-8")
        completed = subprocess.run(["node", str(harness), str(_WORKFLOW), str(scenario)], capture_output=True, text=True, timeout=60)
        if completed.returncode != 0:
            raise AssertionError(completed.stderr)
        output = json.loads(completed.stdout)
        return output["result"], output["calls"]


@unittest.skipUnless(shutil.which("node"), "node is missing")
class BuildTests(unittest.TestCase):

    def test_clean_run_implements_verifies_reviews_and_demos(self):

        result, calls = _run(_args(), {"coder": [_work()], "verifier": [_verification("r1a1")], "code-reviewer": [_review()], "architecture-reviewer": [_review()], "demo": [_demo()]})

        self.assertEqual("passed", result["status"])
        self.assertEqual(["implement r1a1", "gates r1a1", "review r1", "architecture review r1", "demo r1", "impact r1"], [call["label"] for call in calls])

    def test_passed_run_carries_the_impact_report(self):

        result, calls = _run(_args(), _build(1))

        self.assertEqual(_impact(), result["impact"])

    def test_impact_analyst_gets_the_range_of_the_verified_head(self):

        result, calls = _run(_args(), _build(1))

        self.assertIn(f"Base: {_BASE}. Head: feedface.", _prompts(calls, "impact-analyst")[0])

    def test_impact_analyst_without_result_does_not_fail_the_build(self):

        result, calls = _run(_args(), {**_build(1), "impact-analyst": [None]})

        self.assertEqual(("passed", ["the impact analyst returned no result"]), (result["status"], result["impact"]["problems"]))

    def test_demo_defects_do_not_start_the_impact_analysis(self):

        result, calls = _run(
            _args(limits={"demos": 1}),
            {**_build(1), "demo": [_demo("A backslash shows.")]},
        )

        self.assertEqual([], _prompts(calls, "impact-analyst"))

    def test_start_command_runs_the_base_gate_runner_with_ordered_gates(self):

        result, calls = _run(
            _args(allowProtected=["config/lint/**"]),
            {"coder": [_work()], "verifier": [_verification("r1a1")], "code-reviewer": [_review()], "architecture-reviewer": [_review()], "demo": [_demo()]},
        )

        self.assertEqual(
            "Start command:\n"
            f"git show {_BASE}:scripts/feature-factory/gates.py | python3 - start --base {_BASE} --slug otp-search --run r1a1 "
            "--allow 'config/lint/**' integrity lint unit",
            calls[1]["prompt"],
        )

    def test_gate_failure_goes_back_to_the_coder_with_the_excerpt(self):

        result, calls = _run(
            _args(),
            {
                "coder": [_work(), _work()],
                "verifier": [_verification("r1a1", failing={"lint": "f1"}), _verification("r1a2")],
                "code-reviewer": [_review()],
                "architecture-reviewer": [_review()],
                "demo": [_demo()],
            },
        )

        self.assertEqual("passed", result["status"])
        self.assertIn("### Gate lint: fail (exit code 1)\nFull log: build/lint.log\nlint broke", calls[2]["prompt"])

    def test_missing_gate_result_counts_as_failure(self):

        result, calls = _run(
            _args(limits={"attempts": 1}),
            {"coder": [_work()], "verifier": [_verification("r1a1", missing=("unit",))]},
        )

        self.assertEqual(("failed", "verification-exhausted"), (result["status"], result["reason"]))
        self.assertIn("### Gate unit: no result", result["detail"])

    def test_same_failure_three_times_stops_as_stalled(self):

        result, calls = _run(
            _args(),
            {
                "coder": [_work(), _work(), _work()],
                "verifier": [_verification(f"r1a{attempt}", failing={"unit": "same"}) for attempt in (1, 2, 3)],
            },
        )

        self.assertEqual(("failed", "stalled"), (result["status"], result["reason"]))
        self.assertEqual(6, len(calls))

    def test_changing_failures_stop_after_the_attempt_limit(self):

        result, calls = _run(
            _args(limits={"attempts": 2}),
            {
                "coder": [_work(), _work()],
                "verifier": [_verification("r1a1", failing={"unit": "one"}), _verification("r1a2", failing={"unit": "two"})],
            },
        )

        self.assertEqual(("failed", "verification-exhausted"), (result["status"], result["reason"]))

    def test_environment_error_stops_the_run(self):

        result, calls = _run(_args(), {"coder": [_work()], "verifier": [_verification("r1a1", environment="unit")]})

        self.assertEqual(("failed", "environment"), (result["status"], result["reason"]))
        self.assertEqual(2, len(calls))

    def test_result_for_another_run_is_rejected(self):

        result, calls = _run(_args(), {"coder": [_work()], "verifier": [_verification("r9a9")]})

        self.assertEqual(("failed", "environment"), (result["status"], result["reason"]))

    def test_blocker_stops_before_verification(self):

        result, calls = _run(_args(), {"coder": [_work(blockers=["The plan needs a new library."])]})

        self.assertEqual(("failed", "blocked", ["The plan needs a new library."]), (result["status"], result["reason"], result["detail"]))
        self.assertEqual(["implement r1a1"], [call["label"] for call in calls])

    def test_high_or_medium_finding_goes_back_to_the_coder_with_all_findings(self):
        for severity in ("high", "medium"):
            with self.subTest(severity=severity):

                result, calls = _run(_args(), _build(2, code=[_review(severity, "low"), _review()]))

                self.assertEqual(("passed", 2, []), (result["status"], result["rounds"], result["findings"]))
                feedback = _prompts(calls, "coder")[1]
                self.assertIn(f"C1.1 [{severity}, intent] search.src:3: {severity} problem\n   Required change: fix it", feedback)
                self.assertIn("C1.2 [low, intent] search.src:3: low problem", feedback)

    def test_architecture_finding_goes_back_to_the_coder(self):

        result, calls = _run(_args(), _build(2, architecture=[_review("medium", standpoint="placement"), _review()]))

        self.assertEqual(("passed", 2), (result["status"], result["rounds"]))
        self.assertIn("A1.1 [medium, placement] search.src:3: medium problem", _prompts(calls, "coder")[1])

    def test_each_reviewer_has_its_own_standpoints(self):

        result, calls = _run(_args(), _build(1))

        standpoints = {
            call["agentType"]: call["schema"]["properties"]["findings"]["items"]["properties"]["standpoint"]["enum"]
            for call in calls
            if call["phase"] == "Code review"
        }
        self.assertEqual(
            {
                "code-reviewer": ["intent", "conventions", "bugs", "cheating", "redundancy", "nitpicks", "other"],
                "architecture-reviewer": ["placement", "naming", "clarity", "unused", "other"],
            },
            standpoints,
        )

    def test_earlier_findings_go_to_both_reviewers(self):

        result, calls = _run(_args(), _build(3, code=[_review("high"), _review(), _review()], architecture=[_review(), _review("medium", standpoint="naming"), _review()]))

        self.assertEqual("passed", result["status"])
        for agent_type in ("code-reviewer", "architecture-reviewer"):
            first, second, third = _prompts(calls, agent_type)
            self.assertNotIn("## Earlier findings", first)
            self.assertIn("C1.1 [high, intent] search.src:3: high problem\n   Required change: fix it\n   State: open in the last review", second)
            self.assertIn("C1.1 [high, intent] search.src:3: high problem\n   Required change: fix it\n   State: not reported in the last review", third)
            self.assertIn("A2.1 [medium, naming] search.src:3: medium problem\n   Required change: fix it\n   State: open in the last review", third)

    def test_lows_at_the_threshold_pass_and_are_reported(self):

        result, calls = _run(
            _args(),
            _build(1, code=[_review("low")], architecture=[_review("low", standpoint="clarity")], added_lines=2500),
        )

        self.assertEqual(("passed", 1), (result["status"], result["rounds"]))
        self.assertEqual(["C1.1", "A1.1"], [finding["id"] for finding in result["findings"]])
        self.assertIn("## Open low findings\n\nC1.1 [low, intent]", _prompts(calls, "demo")[0])

    def test_lows_above_the_threshold_go_back_to_the_coder(self):

        result, calls = _run(
            _args(),
            _build(2, code=[_review("low", "low"), _review("low")], architecture=[_review("low", standpoint="clarity"), _review()], added_lines=2500),
        )

        reviews = [entry for entry in result["history"] if entry["step"] == "review"]
        self.assertEqual(("passed", 2), (result["status"], result["rounds"]))
        self.assertEqual([(3, 2), (1, 2)], [(entry["low"], entry["allowedLows"]) for entry in reviews])

    def test_one_low_passes_without_code_and_the_threshold_is_a_limit(self):

        without_code, _ = _run(_args(), _build(1, code=[_review("low")], added_lines=0))
        raised, _ = _run(_args(limits={"lowsPerKloc": 8}), _build(1, code=[_review("low", "low", "low", "low")]))

        self.assertEqual(("passed", "passed"), (without_code["status"], raised["status"]))

    def test_new_findings_continue_without_a_round_limit(self):

        result, calls = _run(_args(), _build(9, code=[_review("high") for _ in range(8)] + [_review()]))

        self.assertEqual(("passed", 9), (result["status"], result["rounds"]))

    def test_same_finding_in_three_reviews_stops_as_stalled(self):

        result, calls = _run(
            _args(),
            _build(3, code=[_review("medium"), _review("medium", earlier="C1.1"), _review("medium", earlier="C1.1")]),
        )

        self.assertEqual(("failed", "stalled"), (result["status"], result["reason"]))
        self.assertIn("C1.1 [medium, intent] search.src:3: medium problem", result["detail"])
        self.assertEqual(["C1.1"], [finding["id"] for finding in result["findings"]])

    def test_finding_that_becomes_low_does_not_stall(self):

        result, calls = _run(
            _args(),
            _build(4, code=[_review("high"), _review("high", earlier="C1.1"), _review("low", "medium", earlier="C1.1"), _review()]),
        )

        self.assertEqual(("passed", 4), (result["status"], result["rounds"]))

    def test_reviewer_cannot_repeat_a_finding_of_the_other_reviewer(self):

        result, calls = _run(
            _args(),
            _build(
                4,
                code=[_review("high"), _review("high", earlier="C1.1"), _review(), _review()],
                architecture=[_review(), _review(), _review("medium", standpoint="naming", earlier="C1.1"), _review()],
            ),
        )

        self.assertEqual(("passed", 4), (result["status"], result["rounds"]))
        self.assertIn("A3.1 [medium, naming]", _prompts(calls, "coder")[3])

    def test_dispute_goes_to_both_reviewers_once(self):

        result, calls = _run(
            _args(),
            _build(
                3,
                work=[_work(), _work(disputes={"C1.1": "ADR 0030 says so.", "C9.9": "Unknown."}), _work()],
                code=[_review("high"), _review("high", earlier="C1.1"), _review()],
            ),
        )

        self.assertEqual("passed", result["status"])
        for agent_type in ("code-reviewer", "architecture-reviewer"):
            first, second, third = _prompts(calls, agent_type)
            self.assertIn("Dispute of the coder: ADR 0030 says so.", second)
            self.assertNotIn("Dispute of the coder", third)

    def test_review_notes_go_to_the_demo_and_the_result(self):

        result, calls = _run(
            _args(),
            _build(1, code=[_review(notes=["Test a real account."])], architecture=[_review(notes=["Update the ADR."])]),
        )

        self.assertEqual(("passed", ["Test a real account.", "Update the ADR."]), (result["status"], result["notes"]))
        self.assertIn("## Review notes\n\n- Test a real account.\n- Update the ADR.", _prompts(calls, "demo")[0])

    def test_dead_reviewer_stops_the_run(self):

        result, calls = _run(_args(), _build(1, architecture=[None]))

        self.assertEqual(("failed", "agent-died"), (result["status"], result["reason"]))
        self.assertIn("architecture-reviewer", result["detail"])

    def test_missing_number_of_added_lines_is_an_environment_error(self):

        result, calls = _run(_args(), _build(1, added_lines=None))

        self.assertEqual(("failed", "environment"), (result["status"], result["reason"]))

    def test_demo_defect_goes_back_through_implementation_verification_review_and_demo(self):

        result, calls = _run(
            _args(),
            {
                "coder": [_work(), _work()],
                "verifier": [_verification("r1a1"), _verification("r2a1")],
                "code-reviewer": [_review(), _review()],
                "architecture-reviewer": [_review(), _review()],
                "demo": [_demo("A backslash shows."), _demo()],
            },
        )

        defect = "1. [demo] strings.xml:7: A backslash shows. Evidence: after-search.mp4 shows it\n   Required change: fix it"
        self.assertEqual(("passed", 2, []), (result["status"], result["rounds"], result["demo"]["defects"]))
        self.assertEqual(
            [
                "implement r1a1",
                "gates r1a1",
                "review r1",
                "architecture review r1",
                "demo r1",
                "implement r2a1",
                "gates r2a1",
                "review r2",
                "architecture review r2",
                "demo r2",
                "impact r2",
            ],
            [call["label"] for call in calls],
        )
        self.assertIn(defect, _prompts(calls, "coder")[1])
        self.assertIn(f"## Defects to check\n\n{defect}", _prompts(calls, "code-reviewer")[1])
        self.assertIn(f"## Earlier defects\n\n{defect}", _prompts(calls, "demo")[1])

    def test_defects_in_every_demo_stop_the_run_with_the_last_demo(self):

        result, calls = _run(
            _args(limits={"demos": 2}),
            {
                "coder": [_work(), _work()],
                "verifier": [_verification("r1a1"), _verification("r2a1")],
                "code-reviewer": [_review(), _review()],
                "architecture-reviewer": [_review(), _review()],
                "demo": [_demo("First defect."), _demo("Second defect.")],
            },
        )

        self.assertEqual(("failed", "demo-exhausted"), (result["status"], result["reason"]))
        self.assertIn("Second defect.", result["detail"])
        self.assertEqual("/repo/.demos/otp-search/index.html", result["demo"]["path"])

    def test_dead_demo_passes_only_without_earlier_defects(self):

        first, _ = _run(_args(), {"coder": [_work()], "verifier": [_verification("r1a1")], "code-reviewer": [_review()], "architecture-reviewer": [_review()], "demo": [None]})
        second, _ = _run(
            _args(),
            {
                "coder": [_work(), _work()],
                "verifier": [_verification("r1a1"), _verification("r2a1")],
                "code-reviewer": [_review(), _review()],
                "architecture-reviewer": [_review(), _review()],
                "demo": [_demo("A backslash shows."), None],
            },
        )

        self.assertEqual("passed", first["status"])
        self.assertEqual(("failed", "agent-died"), (second["status"], second["reason"]))

    def test_same_failure_after_a_pass_is_not_a_stall(self):

        result, calls = _run(
            _args(limits={"stall": 2}),
            {
                "coder": [_work() for _ in range(4)],
                "verifier": [
                    _verification("r1a1", failing={"unit": "same"}),
                    _verification("r1a2"),
                    _verification("r2a1", failing={"unit": "same"}),
                    _verification("r2a2"),
                ],
                "code-reviewer": [_review(), _review()],
                "architecture-reviewer": [_review(), _review()],
                "demo": [_demo("A backslash shows."), _demo()],
            },
        )

        self.assertEqual("passed", result["status"])

    def test_feedback_restarts_a_finished_build(self):

        result, calls = _run(
            _args(feedback="The sheet shows a backslash."),
            {"coder": [_work()], "verifier": [_verification("r1a1")], "code-reviewer": [_review()], "architecture-reviewer": [_review()], "demo": [_demo()]},
        )

        self.assertEqual("passed", result["status"])
        self.assertNotIn("Implement the plan.", calls[0]["prompt"])
        for index in (0, 2, 3, 4):
            self.assertIn("The sheet shows a backslash.", calls[index]["prompt"])

    def test_empty_feedback_is_reported_before_any_agent(self):

        result, calls = _run(_args(feedback=" "), {})

        self.assertEqual(("error", ["feedback must be a text when present"], []), (result["status"], result["problems"], calls))

    def test_invalid_args_are_reported_before_any_agent(self):

        result, calls = _run(_args(gates=["lint", "Lint"], ui="maybe", demo={"platforms": ["phone", "Tablet"], "spec": "x"}, baseSha="develop", limits={"stall": 0, "lowsPerKloc": -1}), {})

        self.assertEqual("error", result["status"])
        self.assertEqual(
            [
                "baseSha must be a commit hash",
                "gate ids must be lowercase words joined by hyphens: Lint",
                "gates must include integrity",
                "ui must be one of added, changed, none",
                "demo platform ids must be lowercase words joined by hyphens: Tablet",
                "limits.stall must be a positive integer",
                "limits.lowsPerKloc must be a number from 0",
            ],
            result["problems"],
        )
        self.assertEqual([], calls)

    def test_change_runs_without_feature_dir_or_spec_lines(self):
        args = _args(kind="change")
        del args["featureDir"]
        del args["artifacts"]

        result, calls = _run(args, _build(1))

        self.assertEqual("passed", result["status"])
        self.assertTrue(calls[0]["prompt"].startswith("Change: otp-search, branch otp-search."))
        for agent_type in ("coder", "code-reviewer", "architecture-reviewer", "demo"):
            self.assertNotIn("Business spec", _prompts(calls, agent_type)[0])
        self.assertIn("Kind: change.", _prompts(calls, "demo")[0])

    def test_each_kind_starts_its_agents_and_names_its_commit_type(self):
        full = ["coder", "verifier", "code-reviewer", "architecture-reviewer", "demo", "impact-analyst"]
        light = ["coder", "verifier", "code-reviewer"]
        for kind, commit_type, agents in (
            ("feature", "feat", full),
            ("change", "feat", full),
            ("fix", "fix", full),
            ("refactor", "refactor", full),
            ("perf", "perf", light),
            ("test", "test", light),
        ):
            with self.subTest(kind=kind):
                result, calls = _run(_args(kind=kind), _build(1))

                self.assertEqual("passed", result["status"])
                self.assertEqual(agents, [call["agentType"] for call in calls])
                self.assertIn(f"Commit type: {commit_type}.", calls[0]["prompt"])

    def test_a_light_build_reports_no_demo_and_no_impact(self):

        result, calls = _run(_args(kind="perf"), _build(1))

        self.assertEqual((None, None, "feedface"), (result["demo"], result["impact"], result["head"]))

    def test_a_light_build_sends_a_review_finding_back_to_the_coder(self):

        result, calls = _run(_args(kind="test"), _build(2, code=[_review("medium"), _review()]))

        self.assertEqual(("passed", 2), (result["status"], result["rounds"]))
        self.assertIn("medium problem", _prompts(calls, "coder")[1])

    def test_feature_is_the_default_kind_and_needs_a_feature_dir(self):
        args = _args()
        del args["featureDir"]

        result, calls = _run(args, {})

        self.assertEqual(["featureDir is missing"], result["problems"])

    def test_unknown_kind_is_reported_before_any_agent(self):

        result, calls = _run(_args(kind="hotfix"), {})

        self.assertEqual((["kind must be one of feature, change, fix, refactor, perf, test"], []), (result["problems"], calls))


if __name__ == "__main__":
    unittest.main()
