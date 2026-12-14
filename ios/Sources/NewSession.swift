import SwiftUI

// The New session sheet, opened from the Sessions cover's "+ New session".
// Not in the reference video: decided in docs/design/sessions.md §6c, the
// New channel sheet's sibling (§6b): Name (optional), Machine (only when
// the server lists machines), Folder (a picker pushed inside the sheet)
// and Harness (Claude Code, Codex CLI or opencode, the machine's default preselected;
// one that isn't installed or signed in there says why: docs/harnesses.md);
// Start sends POST /sessions.

// MARK: - Server

/// A machine the server can start sessions on (GET /machines, docs/machines.md).
/// Read leniently: the machines feature is still being built.
struct MachineInfo: Decodable, Hashable, Sendable, Identifiable {
    let name: String
    /// online, reconnecting, key refused, … (nil: unknown, treated as online).
    var state: String?
    /// The harnesses found there; empty: unknown, unless `probed`.
    var agents: [String]
    /// The server has probed it (the owner's view says when): `agents` is
    /// then the whole truth, and empty means none.
    var probed = false
    var id: String { name }
    var isOnline: Bool { state == nil || state == "online" }
    /// The agents to offer there: nil when unknown (use the server's).
    var knownAgents: [String]? { probed || !agents.isEmpty ? agents : nil }

    private enum Keys: String, CodingKey { case name, state, agents, probed }
    private struct Named: Decodable { let name: String }

    init(name: String, state: String? = nil, agents: [String] = [], probed: Bool = false) {
        self.name = name
        self.state = state
        self.agents = agents
        self.probed = probed
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Keys.self)
        name = try c.decode(String.self, forKey: .name)
        state = try? c.decodeIfPresent(String.self, forKey: .state)
        if let list = try? c.decodeIfPresent([String].self, forKey: .agents) {
            agents = list
        } else if let list = try? c.decodeIfPresent([Named].self, forKey: .agents) {
            agents = list.map(\.name)
        } else {
            agents = []
        }
        probed = ((try? c.decodeIfPresent(String.self, forKey: .probed)) ?? nil) != nil
    }

    /// A sample machine (SB_SAMPLE_MACHINES) as the sheets see it.
    init(_ m: Machine) {
        self.init(name: m.name, state: m.state, agents: m.agents, probed: m.probed != nil)
    }
}

extension MachineInfo {
    /// What the New session and New channel sheets list: the sample machines, or the server's.
    static func load(_ api: API) async -> [MachineInfo] {
        if MachineSamples.enabled { return MachineSamples.machines().map(MachineInfo.init) }
        return await api.machines()
    }

    /// The menu's line for a machine: its name, and its state when it can't be picked.
    var menuTitle: String { isOnline ? name : "\(name) · \(state ?? "offline")" }
}

/// POST /sessions. `machine` goes only when one was chosen.
private struct StartBody: Encodable, Sendable {
    let agent: String
    let dir: String
    let name: String
    let machine: String?

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(agent, forKey: .agent)
        try c.encode(dir, forKey: .dir)
        try c.encode(name, forKey: .name)
        try c.encodeIfPresent(machine, forKey: .machine)
    }
    enum CodingKeys: String, CodingKey { case agent, dir, name, machine }
}

extension API {
    /// The machines, or none: a 404 (a server without machines), an error
    /// or an empty list all mean "this server only" and hide the Machine row.
    func machines() async -> [MachineInfo] {
        let list: [MachineInfo]? = try? await call("GET", "/machines")
        return list ?? []
    }

    /// A machine's folders (its roots), answered by sb-node.
    func folders(machine: String?) async throws -> [ProjectFolder] {
        guard let machine, let q = machine.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) else {
            return try await folders()
        }
        let list: [ProjectFolder]? = try await call("GET", "/folders?machine=\(q)")
        return list ?? []
    }

    func startSession(agent: String, dir: String, name: String, machine: String?) async throws -> AgentSession {
        try await call("POST", "/sessions", body: StartBody(agent: agent, dir: dir, name: name, machine: machine),
                       timeout: agent == "main" ? 35 : nil)
    }
}

// MARK: - Rules

enum NewSessionRules {
    static let caption = "Optional: without one it names itself from its work."

    /// What the field keeps: trimmed of surrounding space.
    static func clean(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// nil: fine (empty is fine). Otherwise why not, for the caption.
    static func problem(_ name: String, live: [String]) -> String? {
        let n = clean(name)
        if n.isEmpty { return nil }
        if live.contains(n) { return "A live session is already named “\(n)”." }
        return nil
    }

    enum Field { case name, folder, other }

    /// Which card a server error belongs under (server.go StartSession, checkWorker).
    static func field(of message: String) -> Field {
        let m = message.lowercased()
        if m.contains("already named") { return .name }
        if m.contains("dir must be") || m.contains("project folder") || m.contains("refusing to mount")
            || m.contains("not a directory") || m.contains("no such file") || m.contains("belongs to a channel") {
            return .folder
        }
        return .other
    }

    /// The body POST /sessions gets, as JSON (for tests): `machine` only when chosen.
    static func body(agent: String, dir: String, name: String, machine: String?) -> Data {
        (try? JSONEncoder().encode(StartBody(agent: agent, dir: dir, name: clean(name), machine: machine))) ?? Data()
    }
}

// MARK: - The sheet

struct NewSessionSheet: View {
    let api: API
    /// Names live sessions already have.
    let live: [String]
    /// SB_SAMPLE_SESSIONS: nothing is sent to the server.
    var sample = false
    /// After the server started it. The sheet has already dismissed itself.
    let started: (AgentSession) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var folder: ProjectFolder?
    @State private var agents: [AgentDef] = []
    @State private var agent = "opencode"
    @State private var pickedHarness = false
    @State private var agentsFailed = false
    /// GET /harnesses; nil: the server can't say (GET /agents instead).
    @State private var harnesses: [MachineHarnesses]?
    @State private var machines: [MachineInfo] = []
    @Environment(\.scenePhase) private var scenePhase
    /// nil: this server.
    @State private var machine: String?
    @State private var starting = false
    @State private var serverError: (field: NewSessionRules.Field, message: String)?
    @State private var detent: PresentationDetent = .medium
    @State private var path: [NewSessionPage] = []
    @FocusState private var focused: Bool

    private var nameProblem: String? { NewSessionRules.problem(name, live: live) }
    private var canStart: Bool {
        nameProblem == nil && folder != nil && !starting && !agentNames.isEmpty && harnessProblem == nil
    }
    /// The chosen machine's harnesses, when the server listed them.
    private var here: MachineHarnesses? { HarnessRules.on(machine, in: harnesses ?? []) }
    /// Why the chosen harness can't start there, if it can't.
    private var harnessProblem: String? { HarnessRules.problem(agent, on: here) }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    nameCard
                    caption(nameCaption.text, error: nameCaption.error, id: "newSessionNameCaption")
                    placeCard.padding(.top, Theme.space20)
                    if let e = serverError, e.field != .name {
                        caption(e.message, error: true, id: "newSessionError")
                    } else if let p = harnessProblem {
                        caption(p, error: true, id: "newSessionHarnessProblem")
                    } else if agentNames.isEmpty, let machine {
                        caption("No agents on \(machine): see Machines on the access page.", error: false, id: "newSessionNoAgents")
                    } else if agentsFailed && harnesses == nil {
                        caption("Couldn't load the agents: opencode is the default.", error: false, id: nil)
                    }
                }
                .padding(.horizontal, Theme.marginInSheet)
                .padding(.top, Theme.space20)
                .padding(.bottom, Theme.space24)
                .disabled(starting)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .top, spacing: 0) { header }
            .background(Theme.sheet)
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: NewSessionPage.self) { _ in
                NewSessionFolderPicker(api: api, machine: machine, selected: folder) { f in
                    folder = f
                    if serverError?.field == .folder { serverError = nil }
                    path.removeAll()
                }
            }
        }
        .presentationDetents([.medium, .large], selection: $detent)
        .presentationDragIndicator(.hidden)
        .presentationBackground(Theme.sheet)
        .interactiveDismissDisabled(starting)
        .preferredColorScheme(.dark)
        .onChange(of: focused) { _, f in
            if f { withAnimation(Motion.morph.animation) { detent = .large } }
        }
        .onChange(of: path) { _, p in
            if !p.isEmpty { withAnimation(Motion.morph.animation) { detent = .large } }
        }
        .task(id: scenePhase) {
            guard scenePhase == .active else { return }
            await followEvents(api, live: !sample && !MachineSamples.enabled, when: HarnessRules.refreshes) {
                await load()
            }
        }
        .accessibilityIdentifier("newSessionSheet")
    }

    // MARK: Header

    private var header: some View {
        ZStack {
            Text("New session")
                .typeStyle(Typography.headline)
                .foregroundStyle(Theme.textOnSheetTitle)
                .lineLimit(1)
                .padding(.horizontal, 96)
            HStack {
                pill {
                    Text("Cancel").foregroundStyle(Theme.textSecondary)
                } action: { dismiss() }
                .disabled(starting)
                .accessibilityIdentifier("newSessionCancel")
                Spacer()
                pill {
                    ZStack {
                        Text("Start")
                            .foregroundStyle(canStart ? Theme.textPrimary : Theme.textDisabled)
                            .opacity(starting ? 0 : 1)
                        if starting { ProgressView().controlSize(.small).tint(Theme.textPrimary) }
                    }
                } action: { Task { await start() } }
                .disabled(!canStart)
                .accessibilityLabel("Start")
                .accessibilityIdentifier("newSessionStart")
            }
        }
        .padding(.horizontal, Theme.space16)
        .padding(.top, Theme.space16)
        .padding(.bottom, Theme.space4)
        .background(Theme.sheet)
    }

    private func pill<L: View>(@ViewBuilder _ label: () -> L, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            label()
                .typeStyle(Typography.bodyLarge)
                .padding(.horizontal, Theme.space16)
                .frame(height: Theme.sizeSheetPill)
                .sessionGlass(Capsule(), fill: Theme.buttonFill)
        }
        .buttonStyle(.plain)
    }

    // MARK: Cards

    private var nameCard: some View {
        card {
            HStack(spacing: 0) {
                icon("character.cursor.ibeam")
                TextField("", text: $name, prompt: Text("Name (optional)").foregroundStyle(Theme.textPlaceholder))
                    .typeStyle(Typography.bodyLarge)
                    .foregroundStyle(Theme.textPrimary)
                    .autocorrectionDisabled()
                    .submitLabel(.done)
                    .focused($focused)
                    .onSubmit { focused = false }
                    .padding(.trailing, Theme.space20)
                    .accessibilityIdentifier("newSessionName")
                    .onChange(of: name) { _, _ in
                        if serverError?.field == .name { serverError = nil }
                    }
            }
            .frame(height: rowHeight)
        }
    }

    private var nameCaption: (text: String, error: Bool) {
        if let e = serverError, e.field == .name { return (e.message, true) }
        if let p = nameProblem { return (p, true) }
        return (NewSessionRules.caption, false)
    }

    private var placeCard: some View {
        card {
            if !machines.isEmpty {
                menuRow(glyph: "desktopcomputer", label: "Machine", value: machine ?? "This server",
                        id: "newSessionMachine") {
                    Picker("Machine", selection: machineSelection) {
                        Text("This server").tag("")
                        ForEach(machines) { m in
                            Text(m.menuTitle)
                                .tag(m.name)
                                .selectionDisabled(!m.isOnline)
                        }
                    }
                }
                divider
            }
            NavigationLink(value: NewSessionPage.folder) {
                HStack(spacing: 0) {
                    icon(folder?.git == true ? "arrow.triangle.branch" : "folder")
                    Text("Folder").typeStyle(Typography.bodyLarge).foregroundStyle(Theme.textPrimary)
                    Spacer(minLength: 12)
                    Text(folder?.name ?? "Choose")
                        .typeStyle(Typography.bodyLarge)
                        .foregroundStyle(serverError?.field == .folder ? Theme.destructive : Theme.textSecondary)
                        .lineLimit(1)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.iconTertiary)
                        .padding(.leading, 10)
                        .padding(.trailing, Theme.space24)
                }
                .frame(height: rowHeight)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("newSessionFolder")
            divider
            menuRow(glyph: "cpu", label: "Harness", value: agentNames.isEmpty ? "None" : HarnessRules.display(agent, in: here),
                    id: "newSessionAgent") {
                Picker("Harness", selection: agentSelection) {
                    if let here {
                        ForEach(here.harnesses) { h in
                            Text(h.menuTitle).tag(h.name).selectionDisabled(!h.ready)
                        }
                    } else {
                        ForEach(agentNames, id: \.self) { Text($0).tag($0) }
                    }
                }
            }
        }
    }

    private func menuRow<M: View>(glyph: String, label: String, value: String, id: String,
                                  @ViewBuilder menu: () -> M) -> some View {
        HStack(spacing: 0) {
            icon(glyph)
            Text(label).typeStyle(Typography.bodyLarge).foregroundStyle(Theme.textPrimary)
            Spacer(minLength: 12)
            Menu {
                menu()
            } label: {
                HStack(spacing: 6) {
                    Text(value).typeStyle(Typography.bodyLarge).foregroundStyle(Theme.textSecondary)
                        .lineLimit(2).minimumScaleFactor(0.85)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Theme.iconTertiary)
                }
                .padding(.trailing, 22)
                .frame(height: rowHeight)
                .contentShape(Rectangle())
            }
            .accessibilityIdentifier(id)
        }
        .frame(height: rowHeight)
    }

    /// "" is this server.
    private var machineSelection: Binding<String> {
        Binding(get: { machine ?? "" }, set: { new in
            let m = new.isEmpty ? nil : new
            guard m != machine else { return }
            machine = m
            pickedHarness = false
            folder = nil  // its roots differ
            if serverError?.field != .name { serverError = nil }
            fitAgent(reset: true)
        })
    }

    private var agentSelection: Binding<String> {
        Binding(get: { agent }, set: { new in
            pickedHarness = true
            agent = new
            if serverError?.field == .other { serverError = nil }
        })
    }

    /// The harnesses GET /harnesses lists there, else the machine's
    /// harnesses when it lists them, else the server's worker agents.
    private var agentNames: [String] {
        if let here { return here.harnesses.map(\.name) }
        if let m = machine, let known = machines.first(where: { $0.name == m })?.knownAgents {
            return known
        }
        let names = agents.filter(\.isWorker).map(\.name)
        return names.isEmpty ? [agent] : names
    }

    /// A new machine (reset) or a first load: its default harness; else
    /// keep the choice while it is offered there.
    private func fitAgent(reset: Bool = false) {
        if let here, reset || !here.harnesses.contains(where: { $0.name == agent }),
           let pick = HarnessRules.preselect(here) {
            agent = pick
            return
        }
        let names = agentNames
        if !names.contains(agent), let first = names.first { agent = first }
    }

    private let rowHeight: CGFloat = 54

    private func card<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        VStack(spacing: 0, content: content)
            .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
    }

    /// The row's symbol, centred 32 pt from the card's edge; the label at 53.
    private func icon(_ name: String) -> some View {
        Image(systemName: name)
            .font(.system(size: 18))
            .foregroundStyle(Theme.iconSecondary)
            .frame(width: 32)
            .padding(.leading, Theme.space16)
            .padding(.trailing, 5)
    }

    private var divider: some View {
        SeparatorLine().padding(.leading, 53).padding(.trailing, Theme.space20)
    }

    private func caption(_ text: String, error: Bool, id: String?) -> some View {
        Text(text)
            .typeStyle(Typography.footnote)
            .foregroundStyle(error ? Theme.destructive : Theme.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Theme.space16)
            .padding(.top, Theme.space8)
            .accessibilityIdentifier(id ?? "")
            .transaction { $0.animation = nil }
    }

    // MARK: Work

    private func load() async {
        async let a = try? api.agents()
        async let h = sample || MachineSamples.enabled ? HarnessRules.samples() : api.harnesses()
        async let m = sample && !MachineSamples.enabled
            ? [MachineInfo(name: "lab", state: "online", agents: ["opencode", "pi"]), MachineInfo(name: "w2", state: "reconnecting")]
            : MachineInfo.load(api)
        if let list = await a {
            agents = list.filter(\.isWorker)
            fitAgent()
        } else {
            agentsFailed = true
        }
        machines = await m
        if let list = await h { harnesses = list }
        fitAgent(reset: !pickedHarness)
    }

    private func start() async {
        guard canStart, let folder else { return }
        focused = false
        serverError = nil
        starting = true
        defer { starting = false }
        let out: AgentSession
        if sample {
            try? await Task.sleep(for: .milliseconds(400))
            out = AgentSession(id: "sample-new", name: NewSessionRules.clean(name).isEmpty ? nil : NewSessionRules.clean(name),
                               agent: agent, dir: folder.path, status: "starting", prompt: nil, prompt_text: nil)
        } else {
            do {
                out = try await api.startSession(agent: agent, dir: folder.path, name: NewSessionRules.clean(name),
                                                 machine: machine)
            } catch {
                let msg = error.localizedDescription
                serverError = (NewSessionRules.field(of: msg), msg)
                return
            }
        }
        dismiss()
        started(out)
    }
}

enum NewSessionPage: Hashable { case folder }

/// A `separator` line, `separatorPixels` device pixels tall.
struct SeparatorLine: View {
    @Environment(\.displayScale) private var scale
    var body: some View {
        Rectangle().fill(Theme.separator).frame(height: Theme.separatorPixels / scale)
    }
}

// MARK: - Folder picker

/// The folders of this server or of the chosen machine (GET /folders,
/// ?machine=), pushed inside the sheet: the New channel picker's pattern
/// (sessions.md §6b), with the machine. A typed path can be used as is.
struct NewSessionFolderPicker: View {
    let api: API
    let machine: String?
    let selected: ProjectFolder?
    let choose: (ProjectFolder) -> Void

    @State private var folders: [ProjectFolder] = []
    @State private var loading = true
    @State private var failure: String?
    @State private var query = ""

    private var shown: [ProjectFolder] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty, !q.hasPrefix("/"), !q.hasPrefix("~") else { return folders }
        return folders.filter { $0.name.lowercased().contains(q) || $0.path.lowercased().contains(q) }
    }

    private var typedPath: String? {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.hasPrefix("/") && q.count > 1 { return q }
        if q.hasPrefix("~/") && q.count > 2, let p = folders.first?.path,
           let r = p.range(of: #"^/(Users|home)/[^/]+"#, options: .regularExpression) {
            return String(p[r]) + q.dropFirst()
        }
        return nil
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                search
                if let typedPath {
                    card {
                        row(ProjectFolder(name: URL(fileURLWithPath: typedPath).lastPathComponent, path: typedPath, git: false),
                            title: "Use \(NewChannelRules.short(typedPath))", glyph: "folder.badge.plus")
                    }
                    .padding(.top, Theme.space16)
                }
                if loading {
                    ProgressView().tint(Theme.textSecondary).frame(maxWidth: .infinity).padding(.top, 40)
                } else if let failure {
                    empty("exclamationmark.triangle", failure)
                } else if folders.isEmpty {
                    empty("folder", "No project folders \(machine.map { "on \($0)" } ?? "on the server"). Type a folder's full path above.")
                } else if shown.isEmpty {
                    empty("magnifyingglass", "No folder matches “\(query)”.")
                } else {
                    card {
                        ForEach(Array(shown.enumerated()), id: \.element.id) { i, f in
                            if i > 0 { SeparatorLine().padding(.leading, 53).padding(.trailing, Theme.space20) }
                            row(f, title: f.name, glyph: f.git ? "arrow.triangle.branch" : "folder")
                        }
                    }
                    .padding(.top, Theme.space16)
                }
            }
            .padding(.horizontal, Theme.marginInSheet)
            .padding(.top, Theme.space8)
            .padding(.bottom, Theme.space24)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Theme.sheet)
        .navigationTitle(machine.map { "Folder on \($0)" } ?? "Folder")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.visible, for: .navigationBar)
        .task { await load() }
    }

    private var search: some View {
        HStack(spacing: Theme.space8) {
            Image(systemName: "magnifyingglass").font(.system(size: 16)).foregroundStyle(Theme.iconTertiary)
            TextField("", text: $query, prompt: Text(folders.count > 8 || failure != nil || folders.isEmpty
                                                     ? "Search, or type a path" : "Type a path")
                .foregroundStyle(Theme.textPlaceholder))
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textPrimary)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .accessibilityIdentifier("folderSearch")
        }
        .padding(.horizontal, Theme.space16)
        .frame(height: 44)
        .background(Capsule().fill(Theme.sheetCard))
    }

    private func row(_ f: ProjectFolder, title: String, glyph: String) -> some View {
        Button { choose(f) } label: {
            HStack(spacing: 0) {
                Image(systemName: glyph)
                    .font(.system(size: 18))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 32)
                    .padding(.leading, Theme.space16)
                    .padding(.trailing, 5)
                VStack(alignment: .leading, spacing: Theme.space2) {
                    Text(title).typeStyle(Typography.bodyLarge).foregroundStyle(Theme.textPrimary).lineLimit(1)
                    Text(NewChannelRules.short(f.path))
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textSecondary)
                        .lineLimit(1)
                        .truncationMode(.head)
                }
                Spacer(minLength: Theme.space8)
                if selected?.path == f.path {
                    Image(systemName: "checkmark")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(Theme.iconPrimary)
                        .padding(.trailing, 22)
                }
            }
            .frame(minHeight: 62)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("folder-row-\(f.name)")
    }

    private func empty(_ glyph: String, _ text: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: glyph).font(.system(size: 26)).foregroundStyle(Theme.iconTertiary)
            Text(text)
                .typeStyle(Typography.callout)
                .foregroundStyle(Theme.textSecondary)
                .multilineTextAlignment(.center)
                .accessibilityIdentifier("folderEmpty")
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, Theme.space24)
        .padding(.top, 36)
    }

    private func card<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        VStack(spacing: 0, content: content)
            .background(Theme.sheetCard, in: RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous))
    }

    private func load() async {
        loading = true
        defer { loading = false }
        if ProcessInfo.processInfo.environment["SB_SAMPLE_SESSIONS"] == "1" || MachineSamples.enabled {
            if machine != nil {  // a sample machine's roots
                folders = [ProjectFolder(name: "api", path: "/home/luiz/work/api", git: true),
                           ProjectFolder(name: "site", path: "/home/luiz/work/site", git: false)]
                return
            }
            folders = [ProjectFolder(name: "switchboard", path: "/Users/luiz/projects/switchboard", git: true),
                       ProjectFolder(name: "dednets", path: "/Users/luiz/projects/dednets", git: true),
                       ProjectFolder(name: "notes", path: "/Users/luiz/notes", git: false)]
            return
        }
        do {
            folders = try await api.folders(machine: machine)
            failure = nil
        } catch let e as APIError where e.status == 404 {
            failure = "This server can't list folders yet. Type a folder's full path above."
        } catch {
            failure = "Couldn't load the folders: \(error.localizedDescription) Type a folder's full path above."
        }
    }
}
