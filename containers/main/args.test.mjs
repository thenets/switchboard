import { test } from "node:test";
import assert from "node:assert/strict";
import { channelArgs, endCallRecord, firstTaskArgs, harnessesArgs, laterRecord, machineEnrollmentArgs, profilePrompt, projectActionArgs, speakRecord, startArgs, turnKind } from "./args.mjs";

test("start_worker without a harness leaves it to the machine's default", () => {
  assert.deepEqual(startArgs({ folder: "/p/api", name: "api" }),
    ["start", "--dir", "/p/api", "--name", "api", "--no-wait"]);
});

test("start_worker with a harness and a machine", () => {
  assert.deepEqual(startArgs({ folder: "~/work/api", name: "api", harness: "Claude Code", machine: "macbook" }),
    ["start", "--harness", "Claude Code", "--machine", "macbook", "--dir", "~/work/api", "--name", "api", "--no-wait"]);
});

test("the old agent field still names the harness", () => {
  assert.deepEqual(startArgs({ folder: "/p", name: "n", agent: "opencode" }).slice(0, 3), ["start", "--harness", "opencode"]);
});

test("create_channel passes the harness only when named", () => {
  assert.deepEqual(channelArgs({ name: "docs", folder: "/p", topic: "t" }),
    ["channel", "new", "docs", "--folder", "/p", "--topic", "t"]);
  assert.deepEqual(channelArgs({ name: "docs", folder: "/p", topic: "t", harness: "claude", machine: "lab" }).slice(7),
    ["--agent", "claude", "--machine", "lab"]);
});

test("list_harnesses", () => {
  assert.deepEqual(harnessesArgs(), ["harnesses", "--json"]);
  assert.deepEqual(harnessesArgs("this"), ["harnesses", "--json", "--machine", "this"]);
});

test("main can only file a machine enrollment request, with literal values", () => {
  assert.deepEqual(machineEnrollmentArgs({ name: "lab", host: "lab.local", user: "dev" }),
    ["machines", "add", "--request", "--host=lab.local", "--user=dev", "--", "lab"]);
  assert.deepEqual(machineEnrollmentArgs({
    name: "--enroll", host: "--password", user: "dev", port: 2222, roots: ["/work/with space"], key: "/ignored",
  }), ["machines", "add", "--request", "--host=--password", "--user=dev", "--port=2222",
    "--root=/work/with space", "--", "--enroll"]);
});

// TN-492: what each turn is, and what speak and wait_for_result write.

test("turnKind tells voice, acknowledged voice, events and typed text apart", () => {
  assert.equal(turnKind("[voice] what's the latest commit on vita"), "voice");
  assert.equal(turnKind('[voice] latest commit on vita and atreonova\n[acknowledged aloud: "Sure, checking both."]'), "voice-acked");
  assert.equal(turnKind("[switchboard event] channel vita: done — On sb/vita, 26dce8a."), "event");
  assert.equal(turnKind("[switchboard note] Luiz updated his profile.\n[switchboard event] channel vita: done — ok"), "event");
  assert.equal(turnKind("[switchboard note] Luiz said goodbye.\n[voice] hello again"), "voice");
  assert.equal(turnKind("list my channels"), "text");
});

test("wait_for_result on an event turn writes nothing: its note is never said", () => {
  assert.equal(laterRecord("event", "atreonova commit info", 1), null);
  assert.deepEqual(laterRecord("voice-acked", "vita is running the build", 1),
    { later: true, text: "vita is running the build", time: 1 });
  // Elsewhere the server decides (a fixed line, never the note).
  assert.deepEqual(laterRecord("voice", "n", 1), { later: true, text: "n", time: 1 });
});

test("speak writes the written form, and the spoken one only when it differs", () => {
  assert.deepEqual(speakRecord({ text: "Vita's latest commit is 26dce8a.", spoken: "Vita's latest commit is two six d c e eight a." }, 1),
    { text: "Vita's latest commit is 26dce8a.", spoken: "Vita's latest commit is two six d c e eight a.", details: "", time: 1 });
  assert.deepEqual(speakRecord({ text: "Done.", spoken: "Done." }, 1), { text: "Done.", details: "", time: 1 });
  assert.deepEqual(speakRecord({ text: "Done.", details: "make ok" }, 1), { text: "Done.", details: "make ok", time: 1 });
});

// TN-495: a task given with the start goes to the new worker as its first
// message, queued until Luiz approves the start, not left to memory.
test("start_worker's task is sent to the new session", () => {
  assert.deepEqual(firstTaskArgs("started s-abc (claude in /p/api)", "Fix the login bug"),
    ["send", "s-abc", "--no-wait", "--", "Fix the login bug"]);
  assert.equal(firstTaskArgs("started s-abc (claude in /p/api)", "  "), null);
  assert.equal(firstTaskArgs("started s-abc (claude in /p/api)", undefined), null);
  assert.equal(firstTaskArgs("harness claude is not signed in", "Fix it"), null);
});

// end_call (TN-503): one outbox line the server reads; it ends only the
// voice conversation this turn came from, so a typed turn writes nothing.
test("end_call writes its outbox line on a voice turn", () => {
  assert.deepEqual(endCallRecord("voice", "he said let's finish the call", 5), { end_call: true, why: "he said let's finish the call", time: 5 });
  assert.deepEqual(endCallRecord("voice-acked", "", 6), { end_call: true, why: "", time: 6 });
});

test("end_call writes nothing outside a voice turn", () => {
  assert.equal(endCallRecord("text", "x", 1), null);
  assert.equal(endCallRecord("event", "x", 1), null);
});

test("list_harnesses explains current access and readiness for each machine", async () => {
  const { machineFacts } = await import("./args.mjs");
  const machine = { name: "this", os: "darwin", state: "online", isolation: "host", default: "codex",
    harnesses: [{ name: "codex", display: "Codex CLI", installed: true, signed_in: "yes", ready: true }] };
  const host = machineFacts(JSON.stringify([machine]));
  assert.match(host, /this.*darwin.*host.*Luiz.*files.*devices.*tools/);
  assert.match(host, /default codex/);
  assert.match(host, /Codex CLI.*signed in yes.*ready yes/);
  assert.doesNotMatch(host, /sandbox|only the project folder/i);

  const sandbox = machineFacts(JSON.stringify([{ ...machine, isolation: "container", default: "claude",
    harnesses: [{ name: "claude", display: "Claude Code", installed: true, signed_in: "no", ready: false, message: "Sign in first." }] }]));
  assert.match(sandbox, /this.*darwin.*container.*only the project folder/);
  assert.match(sandbox, /default claude/);
  assert.match(sandbox, /signed in no.*ready no.*Sign in first/);
  assert.equal(machineFacts("error: offline"), "error: offline");
});

test("main delegates machine checks without assuming workers are sandboxed", async () => {
  const { readFile } = await import("node:fs/promises");
  const main = await readFile(new URL("./main.mjs", import.meta.url), "utf8");
  const prompt = main.split("const SYSTEM_BASE = `")[1].split("`;")[0];
  assert.doesNotMatch(prompt, /in sandboxed containers|Inside its container a worker/i);
  assert.match(prompt, /Linux container.*says nothing/);
  assert.match(prompt, /worker on that machine.*attached.*short-lived worker/s);
});


test("Main submits an explicit typed rewrite with the blocked task ID and literal arguments", () => {
  assert.deepEqual(projectActionArgs("retry", "t123cad", { tool: "edit", target: "notes.md", before: "old" }),
    ["project-action", "retry", "t123cad", "edit", "notes.md", "", "old"]);
  assert.deepEqual(projectActionArgs("worker", "worker-id", { tool: "read", target: "notes.md" }),
    ["project-action", "worker", "worker-id", "read", "notes.md"]);
});

test("project task reads have distinct operation IDs", () => {
  assert.deepEqual(projectActionArgs("task", "t-parent", { tool: "read", target: "README.md", operation: "read-first" }),
    ["project-action", "task", "t-parent", "read-first", "read", "README.md"]);
  assert.deepEqual(projectActionArgs("task", "t-parent", { tool: "read", target: "README.md", operation: "read-again" }),
    ["project-action", "task", "t-parent", "read-again", "read", "README.md"]);
});

test("routine replies omit the name even without a profile", () => {
  for (const profile of [null, {}, { name: "Lee", call_me: "Lee" }]) {
    const prompt = profilePrompt(profile);
    assert.match(prompt, /Omit his name/);
    assert.doesNotMatch(prompt, /Address him as/);
  }
});

test("profile keeps nickname, pronunciation and spoken language available", () => {
  const prompt = profilePrompt({ name: "Samuel", call_me: "Sam", pronunciation: "SAM", language: "French" });
  assert.match(prompt, /Preferred name: Sam\. Name: Samuel\./);
  assert.match(prompt, /"SAM"/);
  assert.match(prompt, /in French/);
});
