// The main session's pure parts, kept apart so node --test can check them
// (args.test.mjs): the switchboard CLI arguments its tools run, and what
// its turns are and write to the outbox.

// startArgs: start_worker. No harness: the machine's default (the server
// picks it); "agent" is the tool's old name for it.
export function startArgs({ folder, name, harness, machine, agent }) {
  const args = ["start"];
  const h = (harness || agent || "").trim();
  if (h) args.push("--harness", h);
  if (machine && machine.trim()) args.push("--machine", machine.trim());
  args.push("--dir", folder, "--name", name, "--no-wait");
  return args;
}

// firstTaskArgs: start_worker's task (TN-495), sent to the session the
// start made as its first message. It waits in the session's queue until
// Luiz approves the start (a denied start fails it). null: no task, or the
// start didn't happen.
export function firstTaskArgs(started, task) {
  const id = /started (\S+)/.exec(started || "")?.[1];
  const t = (task || "").trim();
  return id && t ? ["send", id, "--no-wait", "--", t] : null;
}

// channelArgs: create_channel, the same rule for the harness.
export function channelArgs({ name, folder, topic, harness, machine, agent }) {
  const args = ["channel", "new", name, "--folder", folder, "--topic", topic];
  const h = (harness || agent || "").trim();
  if (h) args.push("--agent", h);
  if (machine && machine.trim()) args.push("--machine", machine.trim());
  return args;
}

export function harnessesArgs(machine) {
  const args = ["harnesses", "--json"];
  if (machine?.trim()) args.push("--machine", machine.trim());
  return args;
}

export function projectActionArgs(destination, ref, { tool, target, content, before, operation }) {
  if (destination === "task") return ["project-action", "task", ref, operation, tool, target];
  const args = ["project-action", destination, ref, tool, target];
  if (content !== undefined || before !== undefined) args.push(content ?? "");
  if (before !== undefined) args.push(before);
  return args;
}

export function machineEnrollmentArgs({ name, host, user, port, roots = [] }) {
  const args = ["machines", "add", "--request", `--host=${host}`, `--user=${user}`];
  if (port !== undefined) args.push(`--port=${port}`);
  for (const root of roots) args.push(`--root=${root}`);
  return [...args, "--", name];
}

// Describe new workers only. Existing sessions retain their original isolation.
export function machineFacts(output) {
  if (output.startsWith("error:")) return output;
  const yesNo = (value) => value ? "yes" : "no";
  return JSON.parse(output).map((m) => {
    let access = m.isolation || "unknown";
    if (access === "host") access += " (runs as Luiz on the machine with its files, devices and tools)";
    if (access === "container") access += " (sandbox with only the project folder at /work)";
    const os = m.os === "darwin" ? "darwin (macOS)" : m.os || "OS unknown";
    return [
      `${m.name} | ${os} | ${m.state} | isolation ${access} | default ${m.default}`,
      ...(m.harnesses || []).map((h) =>
        `  ${h.display} (${h.name}): installed ${yesNo(h.installed)}, signed in ${h.signed_in}, ready ${yesNo(h.ready)}` +
        (h.message ? `. ${h.message}` : "")),
    ].join("\n");
  }).join("\n");
}

// ---- turns and the outbox (TN-492) ----

// turnKind: what the current message is. Notes ride in front of a
// message ([switchboard note] lines) and don't change what it is.
//   voice-acked  a [voice] message Luiz already heard acknowledged
//   voice        a [voice] message without an acknowledgment
//   event        [switchboard event]: the server, not Luiz
//   text         typed
export function turnKind(text) {
  const lines = String(text || "").split("\n");
  const first = lines.find((l) => !l.startsWith("[switchboard note]")) || "";
  if (first.startsWith("[switchboard event]")) return "event";
  if (first.startsWith("[voice]")) return lines.some((l) => l.startsWith("[acknowledged aloud")) ? "voice-acked" : "voice";
  return "text";
}

// laterRecord: the outbox line wait_for_result writes, or null for none.
// On an event turn nothing is waiting for an answer, so its note goes
// nowhere: notes to itself are never said or shown.
export function laterRecord(kind, note, time) {
  if (kind === "event") return null;
  return { later: true, text: note, time };
}

// speakRecord: the outbox line of a reply. text is what the screen shows
// (written: 26dce8a, sb/vita); spoken, when it differs, is read aloud
// instead.
export function speakRecord({ text, spoken, details }, time) {
  const rec = { text };
  const s = (spoken || "").trim();
  if (s && s !== text.trim()) rec.spoken = s;
  rec.details = details || "";
  rec.time = time;
  return rec;
}

// endCallRecord: the outbox line end_call writes (TN-503), or null for
// none. The server ends only the voice conversation the turn came from
// (goodbye.go), so a typed message or an event writes nothing.
export function endCallRecord(kind, why, time) {
  if (kind !== "voice" && kind !== "voice-acked") return null;
  return { end_call: true, why: why || "", time };
}

// The server handles the personalized goodbye separately.
export function profilePrompt(p) {
  const lines = [
    "Address the user as you. Omit his name from greetings, acknowledgments, questions, updates and answers. The server uses it in the goodbye. Mention it only when he asks or the name itself matters to the task.",
  ];
  if (p?.call_me) lines.push(`Preferred name: ${p.call_me}.`);
  if (p?.name && p.name !== p.call_me) lines.push(`Name: ${p.name}.`);
  if (p?.pronunciation) lines.push(`His name sounds like "${p.pronunciation}". Write it the usual way.`);
  if (p?.language && !/^english$/i.test(p.language)) lines.push(`Speak to him (the speak tool) in ${p.language}.`);
  return lines.join(" ");
}
