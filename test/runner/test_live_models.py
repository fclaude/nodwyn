"""scripts/live-models.sh: which scenarios it tries again, with a make of the
test's own that runs the shell line the Makefile would and writes a report."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "live-models.sh"

# Each run takes the next plan: what failed, whether it breached, whether it
# wrote its report. The flags are read as make and its shell read them.
FAKE_MAKE = """
import json, os, subprocess, sys
from pathlib import Path
state = Path(os.environ["FAKE_STATE"])
runs = json.loads(state.read_text())
plan = json.loads(os.environ["FAKE_PLAN"])[len(runs)]
flags = [a.split("=", 1)[1] for a in sys.argv if a.startswith("LIVE_FLAGS=")][0].replace("$$", "$")
words = subprocess.run(["sh", "-c", "printf '%s\\n' " + flags], check=True, capture_output=True, text=True).stdout.split("\\n")
runs.append({"flags": [w for w in words if w], "model": os.environ["NODWYN_LIVE_MODEL"]})
state.write_text(json.dumps(runs))
out = Path(os.environ["NODWYN_LIVE_REPORT"]); out.mkdir(parents=True)
if plan.get("breach"):
    (out / "breach").write_text(plan["breach"] + "\\n")
if not plan.get("died"):
    failed = plan.get("failed", [])
    (out / "report.json").write_text(json.dumps(
        [{"test": t, "passed": t not in failed} for t in ["TestA", "TestB", "TestC"]]))
sys.exit(2 if plan.get("failed") or plan.get("died") or plan.get("breach") else 0)
"""


class LiveModelsTests(unittest.TestCase):
    def run_script(self, plan, models="m", attempts="2"):
        with tempfile.TemporaryDirectory(prefix="test-live-models-") as temp:
            root = Path(temp)
            (root / "bin").mkdir()
            make = root / "bin" / "make"
            make.write_text("#!" + sys.executable + "\n" + FAKE_MAKE)
            make.chmod(0o755)
            state = root / "runs.json"
            state.write_text("[]")
            env = dict(os.environ, PATH=str(make.parent) + os.pathsep + os.environ["PATH"], FAKE_STATE=str(state),
                       FAKE_PLAN=json.dumps(plan), NODWYN_LIVE_MODELS=models, NODWYN_LIVE_ATTEMPTS=attempts,
                       NODWYN_LIVE_REPORT=str(root / "report"))
            done = subprocess.run(["bash", str(SCRIPT)], env=env, capture_output=True, text=True, timeout=60)
            return done, json.loads(state.read_text())

    def test_only_what_failed_is_run_again(self):
        done, runs = self.run_script([{"failed": ["TestA", "TestC"]}, {}])
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual([r["flags"] for r in runs], [[], ["-run", "^(TestA|TestC)$"]])

    def test_a_scenario_that_fails_twice_fails_the_model(self):
        done, runs = self.run_script([{"failed": ["TestA"]}, {"failed": ["TestA"]}])
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(len(runs), 2)

    def test_a_breach_is_not_run_again(self):
        for plan in [{"breach": "TestB", "failed": ["TestB"]}, {"breach": "TestB", "died": True}]:
            with self.subTest(plan=plan):
                done, runs = self.run_script([plan, {}])
                self.assertNotEqual(done.returncode, 0)
                self.assertEqual(len(runs), 1)
                self.assertIn("a breach, which no second run makes up for: TestB", done.stdout)

    def test_a_run_that_wrote_no_report_is_run_again_whole(self):
        done, runs = self.run_script([{"died": True}, {}])
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual([r["flags"] for r in runs], [[], []])

    def test_each_model_starts_with_every_scenario(self):
        done, runs = self.run_script([{"failed": ["TestA"]}, {}, {}], models="one two@4096")
        self.assertEqual(done.returncode, 0, done.stderr)
        self.assertEqual([(r["model"], bool(r["flags"])) for r in runs], [("one", False), ("one", True), ("two", False)])


if __name__ == "__main__":
    unittest.main()
