// The switchboard CLI arguments the main session's tools run, kept pure so
// node --test can check them (args.test.mjs).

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

// channelArgs: create_channel, the same rule for the harness.
export function channelArgs({ name, folder, topic, harness, machine, agent }) {
  const args = ["channel", "new", name, "--folder", folder, "--topic", topic];
  const h = (harness || agent || "").trim();
  if (h) args.push("--agent", h);
  if (machine && machine.trim()) args.push("--machine", machine.trim());
  return args;
}

export function harnessesArgs(machine) {
  return machine && machine.trim() ? ["harnesses", "--machine", machine.trim()] : ["harnesses"];
}
