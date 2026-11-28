#!/usr/bin/env python3
"""Opt-in integration: start the actual Brain and four OS-sandboxed Neuron processes."""

import json
import os
import signal
import sqlite3
import subprocess
import tempfile
import time
import unittest
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


@unittest.skipUnless(os.environ.get("BRAIN_TEST_DEV_NEURONS") == "1", "requires native sandbox and Node dependencies")
class DevNeuronProcessesTest(unittest.TestCase):
    def test_four_independent_neurons_register_and_shutdown(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            binary = root / "brain"
            subprocess.run(["go", "build", "-o", str(binary), "./cmd/brain"], cwd=ROOT, check=True)
            import socket
            with socket.socket() as probe:
                probe.bind(("127.0.0.1", 0))
                port = probe.getsockname()[1]
            origin = f"http://127.0.0.1:{port}"
            env = dict(os.environ, HTTP_ADDRESS=f"127.0.0.1:{port}", PROJECTS_FILE=str(root / "test.sqlite"),
                       OPERATOR_USERNAME="ci-operator", OPERATOR_SECRET="ci-fixture-only",
                       BRAIN_LOCAL_DEV="1", BRAIN_LOCAL_MACOS="1", BRAIN_DEV_WORKERS="4", BRAIN_DEV_SLOTS="1")
            # Verify the default rather than an explicitly selected Cortex mode.
            env.pop("BRAIN_DEV_PLUGIN_EXECUTION", None)
            env.pop("BRAIN_DEV_RELOAD_PLUGINS", None)
            log_path = root / "server.log"
            with log_path.open("w+") as log:
                process = subprocess.Popen([str(binary)], cwd=ROOT, env=env, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                try:
                    deadline = time.monotonic() + 65
                    while time.monotonic() < deadline:
                        if process.poll() is not None:
                            self.fail(log_path.read_text())
                        try:
                            request = urllib.request.Request(origin + "/_system/admin/session",
                                data=json.dumps({"username": "ci-operator", "secret": "ci-fixture-only"}).encode(),
                                headers={"Content-Type": "application/json"}, method="POST")
                            with urllib.request.urlopen(request, timeout=1) as response:
                                token = json.load(response)["session"]
                            break
                        except OSError:
                            time.sleep(.25)
                    else:
                        self.fail(log_path.read_text())
                    request = urllib.request.Request(origin + "/_system/admin/neurons", headers={"Authorization": "Bearer " + token})
                    with urllib.request.urlopen(request, timeout=3) as response:
                        status = json.load(response)
                    self.assertTrue(status["configured"])
                    neurons = status["snapshot"]["Neurons"]
                    self.assertEqual({row["ID"] for row in neurons}, {f"local-neuron-{i:02d}" for i in range(1, 5)})
                    self.assertTrue(all(row["Slots"] == 1 and {rt["Kind"] for rt in row["Runtimes"]} ==
                                        {"standalone-typescript", "plugin-typescript-v1", "user-function-v1"} for row in neurons))
                    # Reuse the same actual HTTP/storage/lifecycle suite as Linux.
                    subprocess.run(["node", str(ROOT / "scripts/test-runtime-api.mjs")], cwd=ROOT,
                                   env=dict(env, BRAIN_TEST_ORIGIN=origin), check=True, timeout=360)
                    # Exercise the actual process supervisor, not a mock controller.
                    def control(action):
                        request = urllib.request.Request(origin + "/_system/admin/neurons",
                            data=json.dumps({"id": "local-neuron-01", "action": action, "confirmed": True}).encode(),
                            headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"}, method="POST")
                        with urllib.request.urlopen(request, timeout=65) as response:
                            self.assertEqual(json.load(response)["status"], "success")

                    def inspect():
                        request = urllib.request.Request(origin + "/_system/admin/neurons",
                            headers={"Authorization": "Bearer " + token})
                        with urllib.request.urlopen(request, timeout=3) as response:
                            return json.load(response)

                    control("drain")
                    self.assertTrue(next(n for n in inspect()["snapshot"]["Neurons"] if n["ID"] == "local-neuron-01")["OperatorDraining"])
                    control("resume")
                    control("stop")
                    state = inspect()
                    self.assertEqual(len(state["snapshot"]["Neurons"]), 3)
                    self.assertFalse(next(n for n in state["managed"] if n["ID"] == "local-neuron-01")["Running"])
                    control("start")
                    self.assertEqual(len(inspect()["snapshot"]["Neurons"]), 4)
                    control("restart")
                    self.assertEqual(len(inspect()["snapshot"]["Neurons"]), 4)
                    process.send_signal(signal.SIGTERM)
                    self.assertEqual(process.wait(timeout=15), 0, log_path.read_text())
                finally:
                    try:
                        os.killpg(process.pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                    process.wait(timeout=5)

            # Reproduce an older shared artifact pin against the current
            # checkout using only this disposable test database.
            with sqlite3.connect(env["PROJECTS_FILE"]) as db:
                pin, = db.execute(
                    "SELECT pin_json FROM execution_artifact_pins WHERE project_id='' AND artifact_id='subscriptions'"
                ).fetchone()
                stale = json.loads(pin)
                stale["Digest"] = "0" * 64
                stale_pin = json.dumps(stale)
                db.execute(
                    "UPDATE execution_artifact_pins SET pin_json=? WHERE project_id='' AND artifact_id='subscriptions'",
                    (stale_pin,),
                )
            restart_env = dict(env, BRAIN_DEV_WORKERS="0")
            strict = subprocess.run([str(binary)], cwd=ROOT, env=restart_env,
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=30)
            self.assertNotEqual(strict.returncode, 0)
            self.assertIn("plugin artifact subscriptions@", strict.stdout)
            self.assertIn("execution artifact version already pinned", strict.stdout)
            nonmanaged_env = dict(restart_env, BRAIN_DEV_RELOAD_PLUGINS="1")
            nonmanaged_env.pop("BRAIN_DEV_WORKERS")
            rejected = subprocess.run([str(binary)], cwd=ROOT, env=nonmanaged_env,
                                      stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=30)
            self.assertNotEqual(rejected.returncode, 0)
            self.assertIn("requires managed local Neurons", rejected.stdout)
            with log_path.open("w+") as log:
                process = subprocess.Popen([str(binary)], cwd=ROOT,
                                           env=dict(restart_env, BRAIN_DEV_RELOAD_PLUGINS="1"),
                                           stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                try:
                    deadline = time.monotonic() + 30
                    while time.monotonic() < deadline:
                        if process.poll() is not None:
                            self.fail(log_path.read_text())
                        try:
                            with urllib.request.urlopen(origin + "/_system/livez", timeout=1) as response:
                                self.assertEqual(response.read(), b"ok\\n")
                            break
                        except OSError:
                            time.sleep(.25)
                    else:
                        self.fail(log_path.read_text())
                    process.send_signal(signal.SIGTERM)
                    self.assertEqual(process.wait(timeout=15), 0, log_path.read_text())
                finally:
                    try:
                        os.killpg(process.pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                    process.wait(timeout=5)
            with sqlite3.connect(env["PROJECTS_FILE"]) as db:
                actual, = db.execute(
                    "SELECT pin_json FROM execution_artifact_pins WHERE project_id='' AND artifact_id='subscriptions'"
                ).fetchone()
                self.assertEqual(actual, stale_pin)


if __name__ == "__main__":
    unittest.main()
