import assert from "node:assert/strict";
import { test } from "node:test";
import { MainWorkingState, mainCLIRead, mainResultMessage, maxBootstrapBytes, ownerTurnID } from "./working-state.mjs";

test("Main refreshes bounded state before input after the SDK compact boundary", async () => {
  const commands = [];
  let current = "Initial state\n";
  const state = new MainWorkingState(async ({ action }) => {
    commands.push(action);
    return { block: current };
  });
  await state.refresh("start");
  assert.equal(state.withBootstrap("owner words"), "Initial state\nowner words");
  assert.equal(state.withBootstrap("other words"), "other words");
  current = "Worker finished during compaction\n";
  await state.onSDKMessage({ type: "system", subtype: "compact_boundary", compact_metadata: { trigger: "manual" } });
  assert.equal(state.withBootstrap("status?"), "Worker finished during compaction\nstatus?");
  assert.deepEqual(commands, ["start", "refresh"]);
  current = "é".repeat(maxBootstrapBytes / 2);
  await state.refresh();
  assert.equal(Buffer.byteLength(state.bootstrap), maxBootstrapBytes);
  current += "x";
  await assert.rejects(state.refresh(), /invalid Main working state/);
});

test("an incomplete SDK result turn leaves its notification pending across replacement", async () => {
  let pending = { id: "result:t012345" };
  const operations = [];
  const command = async (cmd) => {
    operations.push(cmd);
    if (cmd.action === "handled") pending = null;
    return { block: pending ? "Result remains pending\n" : "Result handled\n" };
  };
  const state = new MainWorkingState(command);
  assert.equal(await state.checkpointSDKResult({ notice: pending }, { type: "result", subtype: "error_during_execution" }), true);
  assert.deepEqual(operations, []);
  const replacement = new MainWorkingState(command);
  await replacement.refresh("start");
  assert.equal(replacement.withBootstrap("next"), "Result remains pending\nnext");
  assert.equal(await replacement.checkpointSDKResult({ notice: pending }, { type: "result", subtype: "success" }), false);
  assert.deepEqual(operations, [{ action: "start" }, { action: "handled", id: "result:t012345" }]);
  assert.equal(pending, null);
});

test("Main's live result input only has access to observational CLI commands", () => {
  assert.equal(ownerTurnID("[switchboard owner turn t123cad]\n[voice] build"), "t123cad");
  assert.equal(ownerTurnID("[switchboard result] completed a worker"), undefined);
  assert.equal(mainCLIRead(["project-action", "worker", "worker", "write", "a.go"]), false);
  assert.equal(mainCLIRead(["project-action", "show", "t123cad"]), true);
  assert.equal(mainCLIRead(["project-action", "retry", "t123cad", "read", "a.go"]), false);
  assert.equal(mainCLIRead(["request-stop", "s012345"]), false);
});


test("Main can surface a persisted project rewrite from read-only result mode", () => {
  const notice = { task: "t123cad", summary: "The edit did not match.", rewrite_available: true };
  const message = mainResultMessage(notice);
  assert.match(message, /t123cad/);
  assert.match(message, /Use project_action_result/);
  assert.match(message, /in a new owner turn/);
  assert.equal(ownerTurnID(message), undefined);
  assert.equal(mainResultMessage({ task: "t123cad" }), '[switchboard result] {"task":"t123cad"}');
});
