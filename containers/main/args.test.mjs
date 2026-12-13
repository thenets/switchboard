import { test } from "node:test";
import assert from "node:assert/strict";
import { channelArgs, harnessesArgs, startArgs } from "./args.mjs";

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
  assert.deepEqual(harnessesArgs(), ["harnesses"]);
  assert.deepEqual(harnessesArgs("this"), ["harnesses", "--machine", "this"]);
});
