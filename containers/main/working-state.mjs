export const maxBootstrapBytes = 8 * 1024;

export class MainWorkingState {
  constructor(command) {
    this.command = command;
    this.bootstrap = "";
  }

  async refresh(action = "refresh") {
    const { block } = await this.command({ action });
    if (typeof block !== "string" || Buffer.byteLength(block) > maxBootstrapBytes) {
      throw new Error("invalid Main working state");
    }
    this.bootstrap = block;
  }

  async onSDKMessage(message) {
    if (message.type === "system" && message.subtype === "compact_boundary") {
      await this.refresh();
    }
  }

  async checkpointSDKResult(turn, message) {
    if (!turn || turn.committed) return false;
    if (message.subtype !== "success") return Boolean(turn.owner || turn.notice);
    if (turn.notice) {
      await this.command({ action: "handled", id: turn.notice.id });
    } else if (turn.owner) {
      const text = !turn.endsCall && typeof message.result === "string" ? message.result.trim().slice(0, 500) : "";
      await this.command({ action: "finish", id: turn.owner, text });
    }
    return false;
  }

  withBootstrap(input) {
    if (!this.bootstrap) return input;
    const result = this.bootstrap + input;
    this.bootstrap = "";
    return result;
  }
}

export function ownerTurnID(text) {
  return /^\[switchboard owner turn (t[a-f0-9]+)\]\n/.exec(text)?.[1];
}

const reads = new Set([
  "ls", "agents", "settings", "profile", "harnesses", "show", "tasks", "screen",
  "channels", "requests", "schedules", "history", "memory",
]);

export function mainCLIRead(args) {
  return reads.has(args[0]) || (args[0] === "project-action" && args[1] === "show");
}

export function mainResultMessage(notice) {
  let text = "[switchboard result] " + JSON.stringify(notice);
  if (notice.rewrite_available) {
    text += "\nUse project_action_result to look up the exact offered pattern. Tell Luiz the reason and task ID. Wait for him to request the retry in a new owner turn. If the lookup is unavailable because Main was replaced, tell Luiz he can recover the offer from the paired device that made the original request.";
  }
  return text;
}
