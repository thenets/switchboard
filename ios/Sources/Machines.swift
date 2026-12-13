import SwiftUI
import Observation

// Remote machines (docs/machines.md §2, §6–§8): what the server's
// /machines routes answer, the states and how each reads on screen, the
// calls, and the sample machines (SB_SAMPLE_MACHINES=1). The screens are
// in MachinesScreen.swift and MachineAdd.swift; their design in
// docs/design/sessions.md §6d.

// MARK: - What the server answers

/// A machine as the owner sees it (`GET /machines`, internal/machines View).
struct Machine: Decodable, Hashable, Sendable, Identifiable {
    var name: String
    var host: String = ""
    var port: Int = 22
    var user: String = ""
    /// A path on the server; never the key itself.
    var key: String = ""
    var roots: [String] = []
    /// "online", "connecting", "not trusted", "reconnecting", "key refused",
    /// "host key changed", "unsupported", "error".
    var state: String = ""
    var reason: String? = nil
    var last_heard: String? = nil
    /// The pinned host key's fingerprint.
    var fingerprint: String? = nil
    /// A scanned key waiting for Trust (W7, or W8's new key).
    var pending_fingerprint: String? = nil
    var os: String? = nil
    var arch: String? = nil
    var node_version: String? = nil
    var agents: [String] = []
    var harnesses: [MachineHarness]? = nil
    var git: Bool = false
    var warnings: [MachineWarning] = []
    var unacked: Int = 0
    var public_key: String? = nil
    /// The file to add the public key to, on the machine.
    var authorized_keys: String? = nil
    /// When the last probe ran (nil: never connected).
    var probed: String? = nil
    /// The harness a session here runs when none is named (nil: the
    /// server's default; docs/harnesses.md).
    var default_harness: String? = nil

    var id: String { name }
    var status: MachineState { MachineState(state) }
    var lastHeard: Date? { ServerTime.parse(last_heard) }
    var address: String { "\(user)@\(host)\(port == 22 ? "" : ":\(port)")" }
    /// Uses the server user's own key (W11 says so).
    var usesDefaultKey: Bool { warnings.contains { $0.id == "W11" } }

    /// §8.1: the warnings that carry a command for him to run.
    var fixes: [MachineWarning] { warnings.filter { $0.fix?.isEmpty == false } }
    /// The rest, one sentence each; W7 and W8 belong to the trust step.
    var plainWarnings: [MachineWarning] {
        warnings.filter { ($0.fix ?? "").isEmpty && $0.id != "W7" && $0.id != "W8" }
    }

    init(name: String) { self.name = name }

    private enum K: String, CodingKey {
        case name, host, port, user, key, roots, state, reason, last_heard, fingerprint, pending_fingerprint,
             os, arch, node_version, agents, harnesses, git, warnings, unacked, public_key, authorized_keys, probed,
             default_harness
    }

    /// Lenient: every field but the name may be missing (the main role's
    /// view has only name, state, agents and roots).
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: K.self)
        name = try c.decode(String.self, forKey: .name)
        host = (try? c.decodeIfPresent(String.self, forKey: .host)) ?? ""
        port = (try? c.decodeIfPresent(Int.self, forKey: .port)) ?? 22
        user = (try? c.decodeIfPresent(String.self, forKey: .user)) ?? ""
        key = (try? c.decodeIfPresent(String.self, forKey: .key)) ?? ""
        roots = (try? c.decodeIfPresent([String].self, forKey: .roots)) ?? []
        state = (try? c.decodeIfPresent(String.self, forKey: .state)) ?? ""
        reason = try? c.decodeIfPresent(String.self, forKey: .reason)
        last_heard = try? c.decodeIfPresent(String.self, forKey: .last_heard)
        fingerprint = try? c.decodeIfPresent(String.self, forKey: .fingerprint)
        pending_fingerprint = try? c.decodeIfPresent(String.self, forKey: .pending_fingerprint)
        os = try? c.decodeIfPresent(String.self, forKey: .os)
        arch = try? c.decodeIfPresent(String.self, forKey: .arch)
        node_version = try? c.decodeIfPresent(String.self, forKey: .node_version)
        agents = (try? c.decodeIfPresent([String].self, forKey: .agents)) ?? []
        harnesses = try? c.decodeIfPresent([MachineHarness].self, forKey: .harnesses)
        git = (try? c.decodeIfPresent(Bool.self, forKey: .git)) ?? false
        warnings = (try? c.decodeIfPresent([MachineWarning].self, forKey: .warnings)) ?? []
        unacked = (try? c.decodeIfPresent(Int.self, forKey: .unacked)) ?? 0
        public_key = try? c.decodeIfPresent(String.self, forKey: .public_key)
        authorized_keys = try? c.decodeIfPresent(String.self, forKey: .authorized_keys)
        probed = try? c.decodeIfPresent(String.self, forKey: .probed)
        default_harness = try? c.decodeIfPresent(String.self, forKey: .default_harness)
    }
}

/// A supported harness on a machine, found or missing (§4).
struct MachineHarness: Decodable, Hashable, Sendable {
    let name: String
    var display: String? = nil
    var found: Bool = false
    var version: String? = nil
    /// "yes", "no", "can't tell".
    var logged_in: String? = nil
    /// One line when it's missing or not logged in; no install commands.
    var message: String? = nil
    /// Its official docs page.
    var link: String? = nil

    var title: String { display?.isEmpty == false ? display! : name }
}

/// A risk warning (§8). `fix`: a command he runs on the machine (§8.1).
struct MachineWarning: Decodable, Hashable, Sendable, Identifiable {
    let id: String
    let text: String
    var fix: String? = nil
    var cant_tell: Bool? = nil
    var acked: Bool? = nil

    var isAcked: Bool { acked == true }
}

/// A host of the server's SSH config, ready to add (§2.1).
struct MachineSuggestion: Decodable, Hashable, Sendable, Identifiable {
    let name: String
    let host: String
    var user: String = ""
    var port: Int = 22
    var identity_file: String? = nil
    var id: String { name + "|" + host }

    init(name: String, host: String, user: String, port: Int, identity_file: String? = nil) {
        self.name = name; self.host = host; self.user = user; self.port = port; self.identity_file = identity_file
    }

    private enum K: String, CodingKey { case name, host, user, port, identity_file }
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: K.self)
        name = try c.decode(String.self, forKey: .name)
        host = try c.decode(String.self, forKey: .host)
        user = (try? c.decodeIfPresent(String.self, forKey: .user)) ?? ""
        port = (try? c.decodeIfPresent(Int.self, forKey: .port)) ?? 22
        identity_file = try? c.decodeIfPresent(String.self, forKey: .identity_file)
    }
}

// MARK: - States

/// The server's machine states (internal/machines/conn.go), and how each
/// reads on screen (sessions.md §6d, States).
enum MachineState: Equatable, Sendable {
    case online, connecting, untrusted, reconnecting, keyRefused, hostKeyChanged, unsupported, error
    case other(String)

    init(_ s: String) {
        switch s {
        case "online": self = .online
        case "connecting", "": self = .connecting
        case "not trusted": self = .untrusted
        case "reconnecting": self = .reconnecting
        case "key refused": self = .keyRefused
        case "host key changed": self = .hostKeyChanged
        case "unsupported": self = .unsupported
        case "error": self = .error
        default: self = .other(s)
        }
    }

    /// Something only he can do: trust a key, add the key again.
    var needsYou: Bool { self == .untrusted || self == .keyRefused || self == .hostKeyChanged }
    /// Lost and waiting: its row and its sessions are dimmed, never red.
    var isStale: Bool { self == .reconnecting }
}

enum MachineDot: Equatable { case online, needsYou, none }

/// The words and marks the screens use, kept here so tests can check them.
enum MachineText {
    /// The line under a machine's name in the list.
    static func rowDetail(_ m: Machine, now: Date = Date()) -> String {
        switch m.status {
        case .online:
            var parts = ["Online"]
            parts.append(m.agents.isEmpty ? (m.probed == nil ? "Not probed yet" : "No agents") : m.agents.joined(separator: ", "))
            if m.unacked > 0 { parts.append(m.unacked == 1 ? "1 warning" : "\(m.unacked) warnings") }
            return parts.joined(separator: " · ")
        case .connecting: return "Connecting…"
        case .untrusted: return "Check its fingerprint and trust it"
        case .reconnecting: return lost(m, now: now)
        case .keyRefused: return "Key refused: add the key again"
        case .hostKeyChanged: return "Host key changed: connection stopped"
        case .unsupported: return "Windows isn't supported yet"
        case .error: return firstLine(m.reason) ?? "Something went wrong"
        case .other(let s): return s.prefix(1).uppercased() + s.dropFirst()
        }
    }

    /// "Connection lost · last heard 4 min ago".
    static func lost(_ m: Machine, now: Date = Date()) -> String {
        guard let at = m.lastHeard else { return "Connection lost" }
        return "Connection lost · last heard \(Ago.text(at, now: now))"
    }

    static func dot(_ m: Machine) -> MachineDot {
        if m.status.needsYou || (m.status == .online && m.unacked > 0) { return .needsYou }
        return m.status == .online ? .online : .none
    }

    /// The tile's glyph, by the OS the probe found.
    static func glyph(_ m: Machine) -> String {
        switch m.os?.lowercased() {
        case "darwin", "macos": "apple.logo"
        case "linux": "server.rack"
        case "windows": "pc"
        default: "desktopcomputer"
        }
    }

    /// "Linux arm64".
    static func platform(_ m: Machine) -> String? {
        guard let os = m.os, !os.isEmpty else { return nil }
        let name = switch os.lowercased() {
        case "darwin": "macOS"
        case "linux": "Linux"
        case "windows": "Windows"
        default: os
        }
        return [name, m.arch ?? ""].filter { !$0.isEmpty }.joined(separator: " ")
    }

    /// The access page's Machines row: the names (or a count past three),
    /// and how many need a look (sessions.md §6d).
    static func accessDetail(_ list: [Machine]?, failure: String?) -> String {
        if let failure { return failure }
        guard let list else { return "Machines that run sessions for this server" }
        if list.isEmpty { return "This server only: add a machine" }
        let names = list.count <= 3 ? list.map(\.name).joined(separator: ", ") : "\(list.count) machines"
        let looks = list.filter { dot($0) == .needsYou || $0.status.isStale }
        if looks.count == 1, let m = looks.first {
            return "\(names) · \(m.name): \(m.status.isStale ? "connection lost" : m.status == .online ? "warnings" : m.state)"
        }
        return looks.isEmpty ? names : "\(names) · \(looks.count) need a look"
    }

    /// "Add this line to ~/.ssh/authorized_keys for luiz on 192.168.50.20".
    static func authorize(_ m: Machine) -> String {
        "Add this line to \(m.authorized_keys ?? "~/.ssh/authorized_keys") for \(m.user) on \(m.host) (if it isn't there already)."
    }

    static func loggedIn(_ h: MachineHarness) -> String? {
        switch h.logged_in {
        case "yes": "logged in"
        case "no": "not logged in"
        default: nil
        }
    }

    private static func firstLine(_ s: String?) -> String? {
        guard let s, !s.isEmpty else { return nil }
        let l = s.split(separator: "\n").first.map(String.init) ?? s
        return l.prefix(1).uppercased() + l.dropFirst()
    }
}

/// The server's rules for a new machine (internal/machines/store.go), checked as he types.
enum MachineRules {
    static let nameRule = "Lowercase letters, digits and -, up to 32."

    static func normalize(_ s: String) -> String {
        String(s.lowercased().map { $0 == " " || $0 == "_" ? "-" : $0 })
    }

    /// nil: fine (empty is not an error yet).
    static func nameProblem(_ n: String, taken: [String]) -> String? {
        if n.isEmpty { return nil }
        if n.count > 32 { return "Up to 32 characters: this is \(n.count)." }
        if let bad = n.first(where: { !(("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "-") }) {
            return "“\(bad)” can't be in a name: use a–z, 0–9 and -."
        }
        if n.hasPrefix("-") { return "A name starts with a letter or a digit." }
        if ["this", "local", "suggestions"].contains(n) { return "“\(n)” is reserved." }
        if taken.contains(n) { return "There's already a machine named \(n)." }
        return nil
    }

    static func validTarget(name: String, host: String, port: String, user: String, taken: [String]) -> Bool {
        !name.isEmpty && nameProblem(name, taken: taken) == nil
            && !host.trimmingCharacters(in: .whitespaces).isEmpty
            && (Int(port).map { (1...65535).contains($0) } ?? false)
            && !user.trimmingCharacters(in: .whitespaces).isEmpty
    }

    /// A root as the server takes it: absolute, or ~ / ~/…; blanks dropped.
    static func cleanRoots(_ roots: [String]) -> [String] {
        roots.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    static func rootProblem(_ r: String) -> String? {
        let t = r.trimmingCharacters(in: .whitespaces)
        if t.isEmpty { return nil }
        if !(t.hasPrefix("/") || t == "~" || t.hasPrefix("~/")) { return "A folder is a full path, or starts with ~/." }
        if t == "~" || t == "~/" || t == "/" { return "Sessions could reach every file in this user's home." }
        return nil
    }

    /// The query of `DELETE /machines/{name}` for his answers (§2.2).
    static func removeQuery(uninstall: Bool, deleteLogs: Bool) -> String {
        uninstall ? "?uninstall=1&logs=\(deleteLogs ? "delete" : "keep")" : "?uninstall=0"
    }

    /// The server's "can't reach the machine" answer to an uninstall (ErrOffline).
    static func isOffline(_ message: String) -> Bool {
        message.lowercased().contains("can't reach the machine")
    }

    /// The server has no machines feature: GET /machines 404s or says so.
    static func isUnavailable(_ e: Error) -> Bool {
        if let a = e as? APIError, a.status == 404 { return true }
        return e.localizedDescription.contains("no remote machines set up")
    }
}

// MARK: - Calls

/// POST /machines.
struct MachineAddBody: Encodable, Sendable {
    let name: String
    let host: String
    let port: Int
    let user: String
    /// "" = the server user's default key.
    let key: String
    let roots: [String]
}

/// POST /machines/{name}: a nil field keeps its value.
struct MachineEditBody: Encodable, Sendable {
    var host: String? = nil
    var port: Int? = nil
    var user: String? = nil
    var key: String? = nil
    var roots: [String]? = nil

    func encode(to e: Encoder) throws {
        var c = e.container(keyedBy: K.self)
        try c.encodeIfPresent(host, forKey: .host)
        try c.encodeIfPresent(port, forKey: .port)
        try c.encodeIfPresent(user, forKey: .user)
        try c.encodeIfPresent(key, forKey: .key)
        try c.encodeIfPresent(roots, forKey: .roots)
    }
    private enum K: String, CodingKey { case host, port, user, key, roots }
}

extension API {
    private func path(_ name: String) -> String {
        "/machines/" + (name.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? name)
    }

    func machineList() async throws -> [Machine] {
        let list: [Machine]? = try await call("GET", "/machines")
        return list ?? []
    }

    func machine(_ name: String) async throws -> Machine {
        try await call("GET", path(name))
    }

    func machineSuggestions() async throws -> [MachineSuggestion] {
        let list: [MachineSuggestion]? = try await call("GET", "/machines/suggestions")
        return list ?? []
    }

    /// The server fetches the host key before it answers: up to 20 s.
    func addMachine(_ body: MachineAddBody) async throws -> Machine {
        try await call("POST", "/machines", body: body, timeout: 40)
    }

    func editMachine(_ name: String, _ body: MachineEditBody) async throws -> Machine {
        try await call("POST", path(name), body: body, timeout: 40)
    }

    func trustMachine(_ name: String, fingerprint: String) async throws -> Machine {
        try await call("POST", path(name) + "/trust", body: ["fingerprint": fingerprint], timeout: 40)
    }

    /// Connects, updates sb-node and probes again; the server waits up to 90 s.
    func checkMachine(_ name: String) async throws -> Machine {
        try await call("POST", path(name) + "/check", timeout: 120)
    }

    func ackMachineWarning(_ name: String, id: String) async throws -> Machine {
        try await call("POST", path(name) + "/ack", body: ["id": id])
    }

    func removeMachine(_ name: String, uninstall: Bool, deleteLogs: Bool) async throws {
        let _: EmptyReply = try await call("DELETE", path(name) + MachineRules.removeQuery(uninstall: uninstall, deleteLogs: deleteLogs),
                                           timeout: 90)
    }
}

/// Any JSON object, ignored.
struct EmptyReply: Decodable, Sendable {}

// MARK: - The model the screens share

/// The machines, kept fresh while a machines screen is open. With
/// SB_SAMPLE_MACHINES=1 every call answers locally and nothing is sent.
@MainActor @Observable
final class MachinesModel {
    let api: API
    let sample: Bool
    var machines: [Machine] = []
    /// nil: not loaded yet.
    var loaded = false
    /// The server has no machines feature, or couldn't be reached.
    var failure: String?
    var unavailable = false

    init(api: API, sample: Bool = MachineSamples.enabled) {
        self.api = api
        self.sample = sample
        if sample {
            machines = MachineSamples.machines()
            loaded = true
        }
    }

    func machine(_ name: String) -> Machine? { machines.first { $0.name == name } }

    func load() async {
        if sample { loaded = true; return }
        do {
            let list = try await api.machineList()
            machines = list
            failure = nil
            unavailable = false
        } catch {
            if MachineRules.isUnavailable(error) {
                unavailable = true
                failure = "This server has no remote machines set up."
                machines = []
            } else {
                failure = "Can't reach the server: \(error.localizedDescription)"
            }
        }
        loaded = true
    }

    private func put(_ m: Machine) {
        if let i = machines.firstIndex(where: { $0.name == m.name }) {
            machines[i] = m
        } else {
            machines.append(m)
            machines.sort { $0.name < $1.name }
        }
    }

    func suggestions() async -> [MachineSuggestion] {
        if sample { return MachineSamples.suggestions }
        return (try? await api.machineSuggestions()) ?? []
    }

    func add(_ body: MachineAddBody) async throws -> Machine {
        let m: Machine
        if sample {
            try await Task.sleep(for: .milliseconds(500))
            m = MachineSamples.added(body)
        } else {
            m = try await api.addMachine(body)
        }
        put(m)
        return m
    }

    func edit(_ name: String, _ body: MachineEditBody) async throws -> Machine {
        var m: Machine
        if sample {
            try await Task.sleep(for: .milliseconds(300))
            m = machine(name) ?? Machine(name: name)
            if let h = body.host { m.host = h }
            if let p = body.port { m.port = p }
            if let u = body.user { m.user = u }
            if let k = body.key { m.key = k.isEmpty ? "/Users/luiz/.ssh/id_ed25519" : k }
            if let r = body.roots { m.roots = r }
        } else {
            m = try await api.editMachine(name, body)
        }
        put(m)
        return m
    }

    func trust(_ name: String, fingerprint: String) async throws -> Machine {
        var m: Machine
        if sample {
            try await Task.sleep(for: .milliseconds(300))
            m = machine(name) ?? Machine(name: name)
            m.fingerprint = m.pending_fingerprint ?? fingerprint
            m.pending_fingerprint = nil
            m.state = "connecting"
            m.warnings.removeAll { $0.id == "W7" || $0.id == "W8" }
        } else {
            m = try await api.trustMachine(name, fingerprint: fingerprint)
        }
        put(m)
        return m
    }

    func check(_ name: String) async throws -> Machine {
        var m: Machine
        if sample {
            try await Task.sleep(for: .milliseconds(900))
            m = MachineSamples.checked(machine(name) ?? Machine(name: name))
        } else {
            m = try await api.checkMachine(name)
        }
        put(m)
        return m
    }

    /// Sets the harness sessions here run when none is named.
    func setDefaultHarness(_ name: String, _ harness: String) async throws {
        var m = machine(name) ?? Machine(name: name)
        if sample {
            m.default_harness = harness
        } else {
            m.default_harness = try await api.setDefaultHarness(machine: name, harness: harness)
        }
        put(m)
    }

    func ack(_ name: String, _ id: String) async throws {
        var m: Machine
        if sample {
            m = machine(name) ?? Machine(name: name)
            if let i = m.warnings.firstIndex(where: { $0.id == id }) { m.warnings[i].acked = true }
            m.unacked = m.warnings.filter { !$0.isAcked && $0.cant_tell != true }.count
        } else {
            m = try await api.ackMachineWarning(name, id: id)
        }
        withAnimation(Motion.list.animation) { put(m) }
    }

    func remove(_ name: String, uninstall: Bool, deleteLogs: Bool) async throws {
        if sample {
            try await Task.sleep(for: .milliseconds(400))
            if uninstall, machine(name)?.status != .online {
                throw APIError(message: "can't reach the machine, so nothing there can be stopped or removed now; remove only its configuration with uninstall=0")
            }
        } else {
            try await api.removeMachine(name, uninstall: uninstall, deleteLogs: deleteLogs)
        }
        withAnimation(Motion.list.animation) { machines.removeAll { $0.name == name } }
    }
}

// MARK: - Sample machines

/// SB_SAMPLE_MACHINES=1 (DEBUG): machines in every state that needs a
/// screen, for screenshots and UI tests. Nothing goes to the server.
enum MachineSamples {
    static var enabled: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["SB_SAMPLE_MACHINES"] == "1"
        #else
        false
        #endif
    }

    static let fingerprintA = "SHA256:q3Ez1hH9pX6m0J2kVv8wYb4rT7cN5sLdA1fGiUoP2eQ"
    static let fingerprintB = "SHA256:Z8yWm2KcF4nR6tB0vJ3pXs9LhQ1dE7gA5uNoIk2rTcV"
    static let publicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK7mQ0Zr5bW1x9oHfJ2c8VtNnLpq3sYdU4aRgE6iBhXk switchboard@mac"

    private static func ago(_ minutes: Double) -> String {
        ISO8601DateFormatter().string(from: Date().addingTimeInterval(-minutes * 60))
    }

    private static func harness(_ name: String, _ display: String, found: Bool, version: String? = nil,
                                logged: String? = nil, user: String, machine: String, link: String) -> MachineHarness {
        var h = MachineHarness(name: name, display: display, found: found, version: version, logged_in: logged)
        if !found {
            h.message = "\(display) isn't installed for \(user) on \(machine)."
            h.link = link
        } else if logged == "no" {
            h.message = "Log in to \(display) on \(machine) as \(user)."
            h.link = link
        }
        return h
    }

    /// The three supported harnesses (§4); names, not the product: our names only in sample data.
    static func harnesses(user: String, machine: String, found: Set<String>) -> [MachineHarness] {
        [harness("opencode", "opencode", found: found.contains("opencode"), version: "0.15.2", logged: "yes",
                 user: user, machine: machine, link: "https://opencode.ai/docs"),
         harness("codex", "Codex CLI", found: found.contains("codex"), version: "0.177.4", logged: "yes",
                 user: user, machine: machine, link: "https://developers.openai.com/codex/cli/"),
         harness("pi", "Pi", found: found.contains("pi"), version: "0.9.1", logged: "can't tell",
                 user: user, machine: machine, link: "https://github.com/earendil-works/pi")]
    }

    static func machines() -> [Machine] {
        var lab = Machine(name: "lab")
        lab.host = "192.168.50.20"; lab.user = "luiz"; lab.key = "/Users/luiz/.ssh/id_ed25519"
        lab.roots = ["~/work", "~/src"]
        lab.state = "online"; lab.last_heard = ago(0.1); lab.fingerprint = fingerprintA
        lab.os = "linux"; lab.arch = "arm64"; lab.node_version = "0.9.3"
        lab.agents = ["opencode", "pi"]; lab.git = true; lab.probed = ago(2)
        lab.harnesses = harnesses(user: "luiz", machine: "lab", found: ["opencode", "pi"])
        lab.public_key = publicKey; lab.authorized_keys = "~/.ssh/authorized_keys"
        lab.warnings = [
            MachineWarning(id: "W10", text: "Agents here can push with this user's git access."),
            MachineWarning(id: "W11", text: "This is the key you use yourself: any machine you add can be reached with it by the server. A key made for Switchboard is easier to revoke."),
            MachineWarning(id: "W12", text: "Whether this machine also accepts passwords over SSH: can't tell.", cant_tell: true),
            MachineWarning(id: "W13", text: "If you don't run this command, sessions on lab will stop whenever the connection drops.",
                           fix: "sudo loginctl enable-linger luiz"),
        ]
        lab.unacked = 3

        var w2 = Machine(name: "w2")
        w2.host = "w2.tail1234.ts.net"; w2.user = "dev"; w2.key = "/Users/luiz/.ssh/switchboard_ed25519"
        w2.roots = ["~/projects"]; w2.state = "reconnecting"; w2.reason = "ssh: connect to host w2.tail1234.ts.net port 22: Operation timed out"
        w2.last_heard = ago(4); w2.fingerprint = fingerprintB; w2.os = "linux"; w2.arch = "amd64"; w2.node_version = "0.9.3"
        w2.agents = ["opencode"]; w2.git = true; w2.probed = ago(30)
        w2.harnesses = harnesses(user: "dev", machine: "w2", found: ["opencode"])
        w2.public_key = publicKey; w2.authorized_keys = "~/.ssh/authorized_keys"

        var mini = Machine(name: "mini")
        mini.host = "mini.local"; mini.user = "luiz"; mini.key = "/Users/luiz/.ssh/mini_ed25519"
        mini.roots = ["~/code"]; mini.state = "key refused"; mini.reason = "the machine doesn't accept the chosen key"
        mini.fingerprint = fingerprintA; mini.os = "darwin"; mini.arch = "arm64"
        mini.public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFq2Lw8mXc3RkTn5bVz0pYJ9sHdG1eA4uKiO7rWtNy6E switchboard-mini"
        mini.authorized_keys = "~/.ssh/authorized_keys"

        var old = Machine(name: "old-box")
        old.host = "192.168.50.31"; old.user = "root"; old.key = "/Users/luiz/.ssh/id_ed25519"
        old.roots = ["/srv/work"]; old.state = "host key changed"; old.reason = "the machine's host key is not the one you trusted"
        old.last_heard = ago(60 * 26); old.fingerprint = fingerprintA; old.pending_fingerprint = fingerprintB
        old.os = "linux"; old.arch = "amd64"
        old.warnings = [
            MachineWarning(id: "W1", text: "Agents here run as root: they can change or delete anything on this machine. A normal user is safer.", acked: true),
            MachineWarning(id: "W8", text: "The machine's identity changed: a reinstall, or someone in the middle. Connection stopped."),
        ]
        old.unacked = 1
        return [lab, mini, old, w2]
    }

    static let suggestions = [
        MachineSuggestion(name: "lab2", host: "192.168.50.22", user: "luiz", port: 22),
        MachineSuggestion(name: "nas", host: "nas.lan", user: "admin", port: 2222, identity_file: "/Users/luiz/.ssh/nas_ed25519"),
    ]

    /// What `POST /machines` would answer: saved, its host key waiting for Trust.
    static func added(_ b: MachineAddBody) -> Machine {
        var m = Machine(name: b.name)
        m.host = b.host; m.port = b.port; m.user = b.user
        m.key = b.key.isEmpty ? "/Users/luiz/.ssh/id_ed25519" : b.key
        m.roots = b.roots; m.state = "not trusted"
        m.pending_fingerprint = fingerprintB
        m.public_key = publicKey
        m.authorized_keys = b.user == "root" ? "/root/.ssh/authorized_keys" : "~/.ssh/authorized_keys"
        m.warnings = [MachineWarning(id: "W7", text: "Check that this fingerprint is the machine's before you trust it.")]
        if b.key.isEmpty {
            m.warnings.append(MachineWarning(id: "W11", text: "This is the key you use yourself: any machine you add can be reached with it by the server. A key made for Switchboard is easier to revoke."))
        }
        m.unacked = m.warnings.count
        return m
    }

    /// What a check would find: online and probed (one harness missing, a §8.1 fix).
    static func checked(_ m0: Machine) -> Machine {
        var m = m0
        guard m.status != .hostKeyChanged, m.status != .keyRefused else { return m }
        m.state = "online"; m.last_heard = ago(0); m.probed = ago(0)
        m.os = m.os ?? "linux"; m.arch = m.arch ?? "arm64"; m.node_version = "0.9.3"; m.git = true
        m.harnesses = harnesses(user: m.user, machine: m.name, found: ["opencode"])
        m.agents = ["opencode"]
        if !m.warnings.contains(where: { $0.id == "W13" }) {
            m.warnings.append(MachineWarning(id: "W13", text: "If you don't run this command, sessions on \(m.name) will stop whenever the connection drops.",
                                             fix: "sudo loginctl enable-linger \(m.user)"))
        }
        m.unacked = m.warnings.filter { !$0.isAcked && $0.cant_tell != true }.count
        return m
    }

    /// Sessions on the sample machines, for the Sessions cover.
    static func sessions() -> [AgentSession] {
        var a = AgentSession(id: "sample-m1", name: nil, agent: "opencode", dir: "/home/luiz/work/api", status: "busy",
                             prompt: nil, prompt_text: nil, title: "API rate limits on lab")
        a.machine = "lab"
        var b = AgentSession(id: "sample-m2", name: nil, agent: "opencode", dir: "/home/dev/projects/site", status: "idle",
                             prompt: nil, prompt_text: nil, title: "Site build on w2")
        b.machine = "w2"; b.stale = true; b.last_heard = ago(4); b.active_at = ago(9)
        return [a, b]
    }
}
