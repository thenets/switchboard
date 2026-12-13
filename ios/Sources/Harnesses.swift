import Foundation

// Harnesses (docs/harnesses.md): the coding agents a session can run,
// Claude Code, Codex CLI and opencode, per machine: installed, signed in, ready, and
// the machine's default. GET /harnesses; the New session sheet offers them
// and a machine's page sets its default.

/// One harness on one machine.
struct HarnessState: Decodable, Hashable, Sendable, Identifiable {
    /// The agent: claude, codex, opencode.
    let name: String
    /// What Luiz sees and says: Claude Code, Codex CLI, opencode.
    var display: String
    var model: String?
    var isolation: String?
    var title: String {
        var parts = [display]
        if let model, !model.isEmpty { parts.append(model) }
        switch isolation {
        case "host": parts.append("on this Mac")
        case "container": parts.append("in a container")
        default: break
        }
        return parts.joined(separator: " · ")
    }
    var installed: Bool
    var version: String?
    /// yes, no, can't tell, not needed.
    var signedIn: String
    var ready: Bool
    var isDefault: Bool
    /// Why it can't start there, one line; nil when ready.
    var message: String?
    var id: String { name }

    private enum Keys: String, CodingKey {
        case name, display, model, isolation, installed, version, signed_in, ready, message
        case isDefault = "default"
    }

    init(name: String, display: String? = nil, model: String? = nil, installed: Bool = true, version: String? = nil,
         signedIn: String = "yes", ready: Bool = true, isDefault: Bool = false, message: String? = nil) {
        self.name = name
        self.display = display ?? name
        self.model = model
        self.installed = installed
        self.version = version
        self.signedIn = signedIn
        self.ready = ready
        self.isDefault = isDefault
        self.message = message
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        name = try c.decode(String.self, forKey: .name)
        display = (try? c.decodeIfPresent(String.self, forKey: .display)) ?? name
        isolation = try? c.decodeIfPresent(String.self, forKey: .isolation)
        model = try? c.decodeIfPresent(String.self, forKey: .model)
        installed = (try? c.decodeIfPresent(Bool.self, forKey: .installed)) ?? true
        version = try? c.decodeIfPresent(String.self, forKey: .version)
        signedIn = (try? c.decodeIfPresent(String.self, forKey: .signed_in)) ?? "can't tell"
        ready = (try? c.decodeIfPresent(Bool.self, forKey: .ready)) ?? true
        isDefault = (try? c.decodeIfPresent(Bool.self, forKey: .isDefault)) ?? false
        message = try? c.decodeIfPresent(String.self, forKey: .message)
    }

    /// Its line in a menu: the name, then why it can't be picked or that
    /// it is the default.
    var menuTitle: String {
        if !ready { return "\(display) · \(installed ? "not signed in" : "not installed")" }
        return isDefault ? "\(title) · default" : title
    }
}

/// The harnesses of one machine ("" for this server).
struct MachineHarnesses: Decodable, Hashable, Sendable {
    /// "" for this server.
    let machine: String
    /// "this" or the machine's name.
    var name: String
    var state: String?
    /// The harness a session there runs when none is named.
    var defaultHarness: String
    var harnesses: [HarnessState]

    private enum Keys: String, CodingKey { case machine, name, state, harnesses, defaultHarness = "default" }

    init(machine: String, name: String? = nil, state: String? = "online", defaultHarness: String,
         harnesses: [HarnessState]) {
        self.machine = machine
        self.name = name ?? (machine.isEmpty ? "this" : machine)
        self.state = state
        self.defaultHarness = defaultHarness
        self.harnesses = harnesses
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        machine = (try? c.decodeIfPresent(String.self, forKey: .machine)) ?? ""
        name = (try? c.decodeIfPresent(String.self, forKey: .name)) ?? (machine.isEmpty ? "this" : machine)
        state = try? c.decodeIfPresent(String.self, forKey: .state)
        defaultHarness = (try? c.decodeIfPresent(String.self, forKey: .defaultHarness)) ?? ""
        harnesses = (try? c.decodeIfPresent([HarnessState].self, forKey: .harnesses)) ?? []
    }
}

/// POST /machines/{name}/default-harness.
private struct DefaultHarnessBody: Encodable, Sendable { let harness: String }
private struct DefaultHarnessReply: Decodable, Sendable { let `default`: String? }

struct HarnessPreview: Decodable, Sendable {
    let worker: HarnessState
    let defaultHarness: HarnessState

    enum CodingKeys: String, CodingKey {
        case worker, defaultHarness = "default"
    }

    var caption: String {
        if worker.name == defaultHarness.name && worker.isolation == defaultHarness.isolation { return worker.title }
        return "\(worker.title) · Default: \(defaultHarness.title)"
    }
}

extension API {
    func harnessPreview(channel: String?) async -> HarnessPreview? {
        var path = URLComponents()
        path.path = "/harness-preview"
        if let channel { path.queryItems = [URLQueryItem(name: "channel", value: channel)] }
        guard let url = path.string else { return nil }
        return try? await call("GET", url)
    }

    /// Every machine's harnesses; nil when the server can't say (an older
    /// server, an error): the sheet then falls back to GET /agents.
    func harnesses() async -> [MachineHarnesses]? {
        try? await call("GET", "/harnesses")
    }

    /// Sets a machine's default harness ("this": this server). Returns the
    /// default now in force.
    @discardableResult
    func setDefaultHarness(machine: String?, harness: String) async throws -> String {
        let m = machine ?? HarnessRules.thisServer
        let path = m.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? m
        let r: DefaultHarnessReply = try await call("POST", "/machines/\(path)/default-harness",
                                                    body: DefaultHarnessBody(harness: harness))
        return r.default ?? harness
    }
}

enum HarnessRules {
    static func refreshes(on event: ServerEvent) -> Bool {
        event.type == "settings" || event.type.hasPrefix("machine.") || event.type == "session.started"
            || (event.type == "session.status" && (event.status == "exited" || event.status == "lost"))
    }

    /// The name the server gives itself in /machines/{name}/default-harness.
    static let thisServer = "this"

    /// The harnesses of `machine` (nil: this server), if the server listed it.
    static func on(_ machine: String?, in all: [MachineHarnesses]) -> MachineHarnesses? {
        all.first { $0.machine == (machine ?? "") }
    }

    /// The harness to preselect: the machine's default, else the first
    /// ready one, else the first.
    static func preselect(_ m: MachineHarnesses) -> String? {
        if m.harnesses.contains(where: { $0.name == m.defaultHarness }) { return m.defaultHarness }
        return (m.harnesses.first(where: \.ready) ?? m.harnesses.first)?.name
    }

    /// The line under the card when the chosen harness can't start there.
    static func problem(_ harness: String, on m: MachineHarnesses?) -> String? {
        guard let h = m?.harnesses.first(where: { $0.name == harness }), !h.ready else { return nil }
        return h.message ?? "\(h.display) can't start there now."
    }

    /// The name to show for an agent: its display name when the server gave one.
    static func display(_ name: String, in m: MachineHarnesses?) -> String {
        m?.harnesses.first(where: { $0.name == name })?.title ?? name
    }

    /// Sample harnesses for SB_SAMPLE_SESSIONS / SB_SAMPLE_MACHINES.
    static func samples() -> [MachineHarnesses] {
        [MachineHarnesses(machine: "", defaultHarness: "opencode", harnesses: [
            HarnessState(name: "claude", display: "Claude Code", version: "2.1.346", signedIn: "no", ready: false,
                         message: "Claude Code isn't signed in on this server: its sessions run in containers, and Switchboard never carries a login into them."),
            HarnessState(name: "codex", display: "Codex CLI", version: "0.177.4"),
            HarnessState(name: "opencode", model: "demo-model", version: "2.5.1", signedIn: "not needed", isDefault: true),
         ]),
         MachineHarnesses(machine: "lab", defaultHarness: "claude", harnesses: [
            HarnessState(name: "claude", display: "Claude Code", version: "2.1.346", isDefault: true),
            HarnessState(name: "codex", display: "Codex CLI", version: "0.177.4"),
            HarnessState(name: "opencode", installed: false, signedIn: "no", ready: false,
                         message: "opencode isn't installed for luiz on lab."),
         ])]
    }
}
