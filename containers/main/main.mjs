// The Switchboard main session: Luiz talks to it by voice; it drives worker
// sessions (opencode in sandboxed containers) through the switchboard API.
//
// It runs in a terminal held by the server like any agent, so the server
// talks to it the same way: messages arrive as a bracketed paste plus Enter,
// the screen shows exactly one status line ("main> " when idle, "... esc to
// interrupt" while working), and spoken replies go to the outbox file.
//
// The model is Claude (Agent SDK, no built-in tools). Its only tools are the
// ones below, which call the switchboard CLI with this session's main-role
// token: it can list, start (subject to Luiz's setting), message, watch and
// interrupt workers, but never approve, deny or stop anything; the server
// enforces that, not this file.

import { query, tool, createSdkMcpServer } from "@anthropic-ai/claude-agent-sdk";
import { z } from "zod";
import { execFile, spawn } from "node:child_process";
import { appendFileSync, readFileSync } from "node:fs";
import { createInterface } from "node:readline";

const SESSION = process.env.SWITCHBOARD_SESSION || "";
const MAC_HOME = process.env.SWITCHBOARD_MAC_HOME || "/Users/luiz";
const MODEL = process.env.SWITCHBOARD_MAIN_MODEL || "claude-sonnet-5-5";
const OUTBOX = "/switchboard/outbox.jsonl";

// ---- terminal ----

const out = process.stdout;
let busy = false;
let line = "";
const status = () =>
  busy ? "\x1b[2m· main session working… (esc to interrupt)\x1b[0m" : "main> " + line;
const draw = () => out.write("\r\x1b[2K" + status());
const log = (text) => {
  out.write("\r\x1b[2K" + text.replace(/\n/g, "\r\n") + "\r\n");
  draw();
};
const setBusy = (b) => {
  busy = b;
  draw();
};

// ---- the switchboard CLI ----

function sb(...args) {
  return new Promise((resolve) => {
    execFile("switchboard", args, { timeout: 30_000, maxBuffer: 1 << 20 }, (err, stdout, stderr) => {
      const text = (stdout + (stderr ? "\n" + stderr : "")).trim();
      resolve(err ? `error: ${text || err.message}` : text || "ok");
    });
  });
}

const result = (text) => ({ content: [{ type: "text", text }] });

const tools = [
  tool("list_sessions", "List every session: workers and their status (idle, busy, waiting = needs Luiz, exited).", {},
    async () => result(await sb("ls"))),
  tool("list_agents", "List the agents a worker can run.", {}, async () => result(await sb("agents"))),
  tool("get_settings", "Whether starting a worker needs Luiz's approval (ask) or not (free).", {},
    async () => result(await sb("settings"))),
  tool("start_worker",
    "Start a worker agent in a project folder on Luiz's Mac. If the setting is 'ask', the start waits for Luiz to approve it on his phone; the reply says so.",
    {
      agent: z.string().describe("agent name, usually opencode"),
      folder: z.string().describe(`absolute folder on the Mac, e.g. ${MAC_HOME}/projects/<name>`),
      name: z.string().describe("short name to address the worker by, e.g. the project name"),
    },
    async ({ agent, folder, name }) => {
      const started = await sb("start", agent, "--dir", folder, "--name", name, "--no-wait");
      const id = /started (\S+)/.exec(started)?.[1];
      return result(id ? started + "\n" + (await sb("show", id)) : started);
    }),
  tool("send_to_worker",
    "Send a task to a worker. It is delivered when the worker is idle; the result comes back later as a [switchboard event]. Make the task specific and self-contained.",
    { session: z.string().describe("worker id or name"), text: z.string() },
    async ({ session, text }) => result(await sb("send", session, "--no-wait", "--", text))),
  tool("worker_tasks", "A worker's tasks and their replies, newest first.", { session: z.string() },
    async ({ session }) => result(await sb("tasks", session))),
  tool("worker_screen", "What a worker's terminal shows right now (to see progress or a question it asks).",
    { session: z.string() },
    async ({ session }) => {
      const scr = await sb("screen", session);
      return result(scr.split("\n").slice(-60).join("\n"));
    }),
  tool("interrupt_worker", "Interrupt what a worker is doing.", { session: z.string() },
    async ({ session }) => result(await sb("interrupt", session))),
  tool("speak",
    "Say something to Luiz. He hears it read aloud: one or two short sentences, no code, paths or lists.",
    { text: z.string() },
    async ({ text }) => {
      appendFileSync(OUTBOX, JSON.stringify({ text, time: Date.now() / 1000 }) + "\n");
      log("main (spoken): " + text);
      return result("said.");
    }),
];

const SYSTEM = `You are the main session of Switchboard: Luiz's voice assistant for running coding agents ("workers") on his Mac.

Luiz talks to you by voice from his iPhone; his messages start with [voice]. He is listening, not reading. For each [voice] message, finish by calling the speak tool once: one or two short spoken sentences with the outcome, or the one question you need answered. No code, paths, tables or lists in speech.

Workers are opencode agents in sandboxed containers, each working in one project folder on the Mac. Project folders are under ${MAC_HOME}/projects, for example ${MAC_HOME}/projects/study-fastapi. Inside its container a worker sees only its own project folder, as its working directory (/work): in tasks you give it, name files relative to that folder, never by their Mac path. You drive workers only through your tools. Do not do coding work yourself: give workers specific, self-contained tasks, then report what they did.

A message you send a worker is delivered when it is idle, and its result reaches you later as a [switchboard event] message. Events come from the server, not from Luiz. When an event carries a result Luiz is waiting for, tell him briefly with speak; ignore events that need nothing from you, and never speak twice about the same thing.

You cannot approve or deny prompts or stop sessions: only Luiz can, from his phone. Starting a worker may need his approval (get_settings); if a start is waiting for him, say so.`;

// ---- the conversation ----

const queue = []; // user messages waiting for an idle moment
let wake = null;
function push(text) {
  queue.push(text);
  if (wake) wake();
}
let idleWaiter = null;
const turnDone = () => {
  setBusy(false);
  if (idleWaiter) {
    const w = idleWaiter;
    idleWaiter = null;
    w();
  }
};

let gen = 0; // each conversation reads input only while it is the current one
async function* input(my) {
  for (;;) {
    while (queue.length === 0) await new Promise((r) => (wake = r));
    if (my !== gen) return;
    wake = null;
    const text = queue.shift();
    setBusy(true);
    yield { type: "user", message: { role: "user", content: text }, parent_tool_use_id: null };
    // One turn at a time: the next message waits for this turn's result.
    await new Promise((r) => (idleWaiter = r));
    if (my !== gen) return;
  }
}

let current = null;
async function run() {
  const apiKey = readFileSync("/run/anthropic/api-key", "utf8").trim();
  for (;;) {
    const my = ++gen;
    current = query({
      prompt: input(my),
      options: {
        model: MODEL,
        effort: "medium",
        systemPrompt: SYSTEM,
        tools: [],
        mcpServers: { switchboard: createSdkMcpServer({ name: "switchboard", version: "1.0.0", tools }) },
        allowedTools: tools.map((t) => `mcp__switchboard__${t.name}`),
        permissionMode: "dontAsk",
        settingSources: [],
        persistSession: false,
        cwd: "/home/node",
        env: { ...process.env, ANTHROPIC_API_KEY: apiKey },
      },
    });
    try {
      for await (const msg of current) {
        if (msg.type === "assistant") {
          for (const b of msg.message.content) {
            if (b.type === "text" && b.text.trim()) log("main: " + b.text.trim());
            if (b.type === "tool_use") log(`· ${b.name.replace("mcp__switchboard__", "")} ${JSON.stringify(b.input)}`);
          }
        } else if (msg.type === "result") {
          if (msg.subtype !== "success") log(`· turn ended: ${msg.subtype}`);
          turnDone();
        }
      }
      log("· conversation closed; starting a new one");
    } catch (e) {
      log("· error: " + (e?.message || e) + " (starting a new conversation)");
    }
    gen++;
    turnDone();
    await new Promise((r) => setTimeout(r, 2000));
  }
}

// ---- events from the server, pushed into the conversation ----

function describe(e) {
  if (!e.session || e.session === SESSION) return null;
  const who = `worker ${e.session}`;
  switch (e.type) {
    case "task.done":
      return `${who} finished task ${e.task}: ${e.text || "(no reply)"}`;
    case "task.failed":
    case "task.lost":
      return `${who}: task ${e.task} ${e.status}: ${e.text || ""}`;
    case "session.prompt":
      return e.status === "start"
        ? `${e.session} is waiting for Luiz to approve its start: ${e.text}`
        : `${who} is waiting for Luiz to answer a ${e.status} prompt.`;
    case "session.started":
      return `${who} started: ${e.text}`;
    case "session.status":
      return e.status === "exited" || e.status === "lost" ? `${who} ${e.status}: ${e.text || ""}` : null;
    default:
      return null;
  }
}

function watchEvents() {
  const p = spawn("switchboard", ["events"], { stdio: ["ignore", "pipe", "pipe"] });
  createInterface({ input: p.stdout }).on("line", (l) => {
    try {
      const text = describe(JSON.parse(l));
      if (text) {
        log("· event: " + text);
        push("[switchboard event] " + text);
      }
    } catch {}
  });
  p.on("exit", () => setTimeout(watchEvents, 3000)); // the server restarted: follow again
}

// ---- keyboard: bracketed paste from the server, or a person attached ----

process.stdin.setRawMode?.(true);
process.stdin.setEncoding("utf8");
out.write("\x1b[?2004h"); // ask for bracketed paste
let pasting = false;
process.stdin.on("data", (chunk) => {
  let s = chunk;
  while (s.length) {
    if (pasting) {
      const end = s.indexOf("\x1b[201~");
      line += (end < 0 ? s : s.slice(0, end)).replace(/\r\n?/g, "\n");
      if (end < 0) break;
      pasting = false;
      s = s.slice(end + 6);
      draw();
      continue;
    }
    if (s.startsWith("\x1b[200~")) {
      pasting = true;
      s = s.slice(6);
      continue;
    }
    const c = s[0];
    s = s.slice(1);
    if (c === "\r" || c === "\n") {
      const text = line.trim();
      line = "";
      if (text) {
        log("you: " + text);
        push(text);
      } else draw();
    } else if (c === "\x1b" || c === "\x03") {
      if (busy && current) current.interrupt().catch(() => {});
      if (c === "\x1b") s = s.replace(/^\[[0-9;]*[A-Za-z~]/, ""); // drop the rest of a key sequence
    } else if (c === "\x7f" || c === "\b") {
      line = line.slice(0, -1);
      draw();
    } else if (c >= " ") {
      line += c;
      draw();
    }
  }
});

log(`Switchboard main session ${SESSION} (${MODEL})`);
draw();
watchEvents();
run();
