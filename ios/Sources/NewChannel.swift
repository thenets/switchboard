import SwiftUI

// The New channel sheet, opened from the sidebar's "+ New channel" row.
// Not in the reference video: Luiz chose its shape (a medium / large
// sheet with a name, a folder picked on a pushed screen, and an agent),
// and its look is derived from the Customize sheet and the Add to chat
// sheet's cards. docs/design/sessions.md, "New channel sheet".

// MARK: - Server

/// A worker agent the server knows (GET /agents).
struct AgentDef: Decodable, Hashable, Sendable {
    let name: String
    let command: [String]?
    let image: String?
    let role: String?

    /// The main session's agent can't run a channel.
    var isWorker: Bool { role != "main" }
}

/// A candidate project folder (GET /folders).
struct ProjectFolder: Decodable, Hashable, Sendable, Identifiable {
    let name: String
    let path: String
    let git: Bool
    var id: String { path }
}

/// What POST /channels answers: a Channel without its live fields.
struct CreatedChannel: Decodable, Sendable {
    let id: String
    let name: String
    let pending: Bool?
    var isPending: Bool { pending ?? false }
}

extension API {
    func agents() async throws -> [AgentDef] {
        let list: [AgentDef]? = try await call("GET", "/agents")
        return list ?? []
    }

    /// 404 from a server older than GET /folders.
    func folders() async throws -> [ProjectFolder] {
        let list: [ProjectFolder]? = try await call("GET", "/folders")
        return list ?? []
    }

    /// `machine`: sent only when one was chosen (docs/machines.md §7).
    func createChannel(name: String, folder: String, topic: String, agent: String, machine: String? = nil) async throws -> CreatedChannel {
        try await call("POST", "/channels", body: NewChannelRules.body(name: name, folder: folder, topic: topic, agent: agent, machine: machine))
    }
}

// MARK: - Rules

/// The server's rules for a channel name (channels.go), checked as Luiz
/// types, and where a server error belongs in the form.
enum NewChannelRules {
    static let maxName = 32
    static let rule = "Lowercase letters, digits and -, up to 32."

    /// What the field keeps of what was typed: lowercase, and spaces and
    /// underscores as -. Anything else stays, so the rule can say why.
    static func normalize(_ s: String) -> String {
        String(s.lowercased().map { $0 == " " || $0 == "_" ? "-" : $0 })
    }

    /// nil: the name is good. Otherwise what's wrong with it, for the
    /// caption under the field. An empty name is not an error yet.
    static func problem(_ name: String, taken: [String]) -> String? {
        if name.isEmpty { return nil }
        if name.count > maxName { return "Up to \(maxName) characters: this is \(name.count)." }
        if let bad = name.first(where: { !(("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "-") }) {
            return "“\(bad)” can't be in a name: use a–z, 0–9 and -."
        }
        if name == "main" || name == "all" { return "“\(name)” is reserved." }
        if taken.contains(name) { return "There's already a #\(name)." }
        return nil
    }

    /// POST /channels' body: `machine` only when chosen.
    static func body(name: String, folder: String, topic: String, agent: String, machine: String?) -> [String: String] {
        var b = ["name": name, "folder": folder, "topic": topic, "agent": agent]
        if let machine { b["machine"] = machine }
        return b
    }

    static func isValid(_ name: String, taken: [String]) -> Bool {
        !name.isEmpty && problem(name, taken: taken) == nil
    }

    enum Field { case name, folder, other }

    /// Which field a server error message is about (channels.go, server.go).
    static func field(of message: String) -> Field {
        let m = message.lowercased()
        if m.hasPrefix("a channel name") || m.hasPrefix("a channel is already named") { return .name }
        if m.contains("dir must be") || m.contains("project folder") || m.contains("refusing to mount")
            || m.contains("channel's folder") || m.contains("channel's clone") || m.hasPrefix("git ") {
            return .folder
        }
        return .other
    }

    /// ~ for the home folder, for display.
    static func short(_ path: String) -> String {
        if let r = path.range(of: #"^/Users/[^/]+"#, options: .regularExpression) {
            return "~" + path[r.upperBound...]
        }
        return path
    }
}

// MARK: - Look

/// Values shared with the Customize sheet (sessions.md, shared values) and
/// the Add to chat sheet's cards (composer.md §3.6).
enum NewChannelStyle {
    static let sheet = Color(white: 21 / 255)          // #151515
    static let card = Color(white: 29 / 255)           // #1D1D1D
    static let divider = Color(white: 47 / 255)        // #2F2F2F
    static let capsule = Color(white: 44 / 255)        // glass capsule, #2B2B2B→#343434
    static let icon = Color(red: 184 / 255, green: 184 / 255, blue: 175 / 255)   // #B8B8AF
    static let label = Color(red: 246 / 255, green: 246 / 255, blue: 244 / 255)  // #F6F6F4
    static let secondary = Color(red: 185 / 255, green: 184 / 255, blue: 178 / 255) // #B9B8B2
    static let chevron = Color(red: 122 / 255, green: 122 / 255, blue: 116 / 255)  // #7A7A74
    static let disabled = Color(white: 87 / 255)       // #575757
    static let error = Color(red: 1, green: 105 / 255, blue: 97 / 255)            // systemRed, dark
    static let rowHeight: CGFloat = 54
    static let radius: CGFloat = 26
}

// MARK: - The sheet

struct NewChannelSheet: View {
    let api: API
    /// Names already used: a clash is caught before the server says so.
    let taken: [String]
    /// Sample channels (SB_SAMPLE_CHANNELS): nothing is sent to the server.
    var sample = false
    /// After the server made it. The sheet has already dismissed itself.
    let created: (CreatedChannel) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var folder: ProjectFolder?
    @State private var topic = ""
    @State private var agents: [AgentDef] = []
    @State private var agent = "opencode"
    @State private var agentsFailed = false
    @State private var creating = false
    @State private var pendingNote = false
    @State private var serverError: (field: NewChannelRules.Field, message: String)?
    @State private var detent: PresentationDetent = .medium
    @State private var path: [NewChannelPage] = []
    @FocusState private var focus: Focus?
    /// Machines (sessions.md §6d): the row shows only when the server lists any.
    @State private var machines: [MachineInfo] = []
    /// nil: this server.
    @State private var machine: String?

    private enum Focus { case name, topic }

    private var nameProblem: String? { NewChannelRules.problem(name, taken: taken) }
    private var canCreate: Bool {
        NewChannelRules.isValid(name, taken: taken) && folder != nil && !creating && !pendingNote && !agentNames.isEmpty
    }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    nameCard
                    caption(nameCaption.text, error: nameCaption.error, id: "newChannelNameCaption")
                    placeCard.padding(.top, 20)
                    if let e = serverError, e.field != .name {
                        caption(e.message, error: true, id: "newChannelError")
                    } else if agentNames.isEmpty, let machine {
                        caption("No agents on \(machine): see Machines on the access page.", error: false, id: "newChannelNoAgents")
                    } else if agentsFailed {
                        caption("Couldn't load the agents: opencode is the default.", error: false, id: nil)
                    }
                    topicCard.padding(.top, 20)
                    if pendingNote {
                        caption("Sent for approval: approve it in the main chat.", error: false, id: "newChannelPending")
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 20)
                .padding(.bottom, 24)
                .disabled(creating || pendingNote)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .top, spacing: 0) { header }
            .background(NewChannelStyle.sheet)
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: NewChannelPage.self) { _ in
                if machine != nil {
                    NewSessionFolderPicker(api: api, machine: machine, selected: folder) { f in
                        folder = f
                        if serverError?.field == .folder { serverError = nil }
                        path.removeAll()
                    }
                } else {
                    NewChannelFolderPicker(api: api, selected: folder) { f in
                        folder = f
                        if serverError?.field == .folder { serverError = nil }
                        path.removeAll()
                    }
                }
            }
        }
        .presentationDetents([.medium, .large], selection: $detent)
        .presentationDragIndicator(.hidden)
        .presentationBackground(NewChannelStyle.sheet)
        .interactiveDismissDisabled(creating)
        .preferredColorScheme(.dark)
        .onChange(of: focus) { _, f in
            if f != nil { withAnimation(.snappy) { detent = .large } }
        }
        .onChange(of: path) { _, p in
            if !p.isEmpty { withAnimation(.snappy) { detent = .large } }
        }
        .task { await loadAgents() }
    }

    // MARK: Header

    /// Cancel / New channel / Create: the Customize sheet's header.
    private var header: some View {
        ZStack {
            Text("New channel")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(.white)
                .lineLimit(1)
                .padding(.horizontal, 96)
            HStack {
                capsule {
                    Text("Cancel").foregroundStyle(NewChannelStyle.secondary)
                } action: { dismiss() }
                .disabled(creating)
                .accessibilityIdentifier("newChannelCancel")
                Spacer()
                capsule {
                    ZStack {
                        Text("Create")
                            .foregroundStyle(canCreate ? Theme.text : NewChannelStyle.disabled)
                            .opacity(creating ? 0 : 1)
                        if creating { ProgressView().controlSize(.small).tint(Theme.text) }
                    }
                } action: { Task { await create() } }
                .disabled(!canCreate)
                .accessibilityLabel("Create")
                .accessibilityIdentifier("newChannelCreate")
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 16)
        .padding(.bottom, 4)
        .background(NewChannelStyle.sheet)
    }

    private func capsule<L: View>(@ViewBuilder _ label: () -> L, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            label()
                .font(.system(size: 17))
                .padding(.horizontal, 16)
                .frame(height: 40)
                .background(Capsule().fill(LinearGradient(colors: [Color(white: 43 / 255), Color(white: 52 / 255)],
                                                          startPoint: .top, endPoint: .bottom)))
                .overlay(Capsule().stroke(Color.white.opacity(0.07), lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    // MARK: Cards

    private var nameCard: some View {
        card {
            HStack(spacing: 0) {
                icon("number")
                TextField("", text: $name, prompt: Text("Name").foregroundStyle(NewChannelStyle.chevron))
                    .font(.system(size: 17))
                    .foregroundStyle(NewChannelStyle.label)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.asciiCapable)
                    .submitLabel(.next)
                    .focused($focus, equals: .name)
                    .onSubmit { focus = nil }
                    .accessibilityIdentifier("newChannelName")
                    .onChange(of: name) { _, typed in
                        let v = NewChannelRules.normalize(typed)
                        if v != typed { name = v }
                        if serverError?.field == .name { serverError = nil }
                    }
                if !name.isEmpty {
                    Text("\(name.count)/\(NewChannelRules.maxName)")
                        .font(.system(size: 13).monospacedDigit())
                        .foregroundStyle(name.count > NewChannelRules.maxName ? NewChannelStyle.error : NewChannelStyle.chevron)
                        .padding(.trailing, 20)
                }
            }
            .frame(height: NewChannelStyle.rowHeight)
        }
    }

    private var nameCaption: (text: String, error: Bool) {
        if let e = serverError, e.field == .name { return (e.message, true) }
        if let p = nameProblem { return (p, true) }
        return (NewChannelRules.rule, false)
    }

    private var placeCard: some View {
        card {
            if !machines.isEmpty {
                machineRow
                divider
            }
            NavigationLink(value: NewChannelPage.folder) {
                HStack(spacing: 0) {
                    icon(folder?.git == true ? "arrow.triangle.branch" : "folder")
                    Text("Folder")
                        .font(.system(size: 17))
                        .foregroundStyle(NewChannelStyle.label)
                    Spacer(minLength: 12)
                    Text(folder?.name ?? "Choose")
                        .font(.system(size: 17))
                        .foregroundStyle(serverError?.field == .folder ? NewChannelStyle.error : NewChannelStyle.secondary)
                        .lineLimit(1)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(NewChannelStyle.chevron)
                        .padding(.leading, 10)
                        .padding(.trailing, 24)
                }
                .frame(height: NewChannelStyle.rowHeight)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("newChannelFolder")
            divider
            HStack(spacing: 0) {
                icon("cpu")
                Text("Agent")
                    .font(.system(size: 17))
                    .foregroundStyle(NewChannelStyle.label)
                Spacer(minLength: 12)
                Menu {
                    Picker("Agent", selection: $agent) {
                        ForEach(agentNames, id: \.self) { Text($0).tag($0) }
                    }
                } label: {
                    HStack(spacing: 6) {
                        Text(agentNames.isEmpty ? "None" : agent).font(.system(size: 17)).foregroundStyle(NewChannelStyle.secondary)
                        Image(systemName: "chevron.up.chevron.down")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(NewChannelStyle.chevron)
                    }
                    .padding(.trailing, 22)
                    .frame(height: NewChannelStyle.rowHeight)
                    .contentShape(Rectangle())
                }
                .accessibilityIdentifier("newChannelAgent")
            }
            .frame(height: NewChannelStyle.rowHeight)
        }
    }

    private var topicCard: some View {
        card {
            HStack(spacing: 0) {
                icon("text.alignleft")
                TextField("", text: $topic, prompt: Text("Topic (optional)").foregroundStyle(NewChannelStyle.chevron))
                    .font(.system(size: 17))
                    .foregroundStyle(NewChannelStyle.label)
                    .lineLimit(1)
                    .submitLabel(.done)
                    .focused($focus, equals: .topic)
                    .onSubmit { focus = nil }
                    .padding(.trailing, 20)
                    .accessibilityIdentifier("newChannelTopic")
            }
            .frame(height: NewChannelStyle.rowHeight)
        }
    }

    /// The machine's harnesses when it lists them, else the server's worker agents.
    private var agentNames: [String] {
        if let m = machine, let known = machines.first(where: { $0.name == m })?.knownAgents {
            return known
        }
        let names = agents.filter(\.isWorker).map(\.name)
        return names.isEmpty ? [agent] : names
    }

    /// Machine, above Folder (§6c's row): "This server", then each machine;
    /// one that isn't online shows its state and can't be picked.
    private var machineRow: some View {
        HStack(spacing: 0) {
            icon("desktopcomputer")
            Text("Machine")
                .font(.system(size: 17))
                .foregroundStyle(NewChannelStyle.label)
            Spacer(minLength: 12)
            Menu {
                Picker("Machine", selection: Binding(get: { machine ?? "" }, set: { new in
                    let m = new.isEmpty ? nil : new
                    guard m != machine else { return }
                    machine = m
                    folder = nil  // its roots differ
                    if serverError?.field != .name { serverError = nil }
                    if !agentNames.contains(agent), let first = agentNames.first { agent = first }
                })) {
                    Text("This server").tag("")
                    ForEach(machines) { m in
                        Text(m.menuTitle).tag(m.name).selectionDisabled(!m.isOnline)
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    Text(machine ?? "This server").font(.system(size: 17)).foregroundStyle(NewChannelStyle.secondary).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(NewChannelStyle.chevron)
                }
                .padding(.trailing, 22)
                .frame(height: NewChannelStyle.rowHeight)
                .contentShape(Rectangle())
            }
            .accessibilityIdentifier("newChannelMachine")
        }
        .frame(height: NewChannelStyle.rowHeight)
    }

    private func card<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        VStack(spacing: 0, content: content)
            .background(RoundedRectangle(cornerRadius: NewChannelStyle.radius, style: .continuous).fill(NewChannelStyle.card))
    }

    /// The row's symbol, centred 31.8 pt from the card's edge; the label
    /// starts at 53.
    private func icon(_ name: String) -> some View {
        Image(systemName: name)
            .font(.system(size: 18))
            .foregroundStyle(NewChannelStyle.icon)
            .frame(width: 32)
            .padding(.leading, 16)
            .padding(.trailing, 5)
    }

    private var divider: some View {
        Rectangle().fill(NewChannelStyle.divider).frame(height: 1)
            .padding(.leading, 53).padding(.trailing, 20)
    }

    private func caption(_ text: String, error: Bool, id: String?) -> some View {
        Text(text)
            .font(.system(size: 13))
            .foregroundStyle(error ? NewChannelStyle.error : NewChannelStyle.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 16)
            .padding(.top, 8)
            .accessibilityIdentifier(id ?? "")
            // Changes at once: two sentences cross-fading read badly.
            .transaction { $0.animation = nil }
    }

    // MARK: Work

    private func loadAgents() async {
        async let m = MachineInfo.load(api)
        do {
            let list = try await api.agents().filter(\.isWorker)
            agents = list
            if !list.contains(where: { $0.name == agent }), let first = list.first { agent = first.name }
        } catch {
            agentsFailed = true
        }
        machines = await m
    }

    private func create() async {
        guard canCreate, let folder else { return }
        focus = nil
        serverError = nil
        creating = true
        defer { creating = false }
        let out: CreatedChannel
        if sample {
            try? await Task.sleep(for: .milliseconds(400))
            out = CreatedChannel(id: "sample-\(name)", name: name, pending: nil)
        } else {
            do {
                out = try await api.createChannel(name: name, folder: folder.path,
                                                  topic: topic.trimmingCharacters(in: .whitespacesAndNewlines), agent: agent,
                                                  machine: machine)
            } catch {
                let msg = error.localizedDescription
                withAnimation(.snappy) { serverError = (NewChannelRules.field(of: msg), msg) }
                return
            }
        }
        if out.isPending {
            // A paired device with the main role: Luiz approves it in the main chat.
            withAnimation(.snappy) { pendingNote = true }
            try? await Task.sleep(for: .seconds(1.6))
        }
        dismiss()
        created(out)
    }
}

enum NewChannelPage: Hashable { case folder }

// MARK: - Folder picker

/// The folders the server offers (GET /folders), pushed inside the sheet.
/// A path typed in the search field can be used as is: that is also the
/// way when the server can't list folders (older than GET /folders).
struct NewChannelFolderPicker: View {
    let api: API
    let selected: ProjectFolder?
    let choose: (ProjectFolder) -> Void

    @State private var folders: [ProjectFolder] = []
    @State private var loading = true
    @State private var failure: String?
    @State private var query = ""
    @FocusState private var searching: Bool

    private var shown: [ProjectFolder] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty, !q.hasPrefix("/"), !q.hasPrefix("~") else { return folders }
        return folders.filter { $0.name.lowercased().contains(q) || $0.path.lowercased().contains(q) }
    }

    /// A typed absolute path (or ~/…), offered as a row.
    private var typedPath: String? {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.hasPrefix("/") && q.count > 1 { return q }
        if q.hasPrefix("~/") && q.count > 2, let home = homeGuess { return home + q.dropFirst() }
        return nil
    }

    /// The server's home folder, read from a listed path.
    private var homeGuess: String? {
        guard let p = folders.first?.path, let r = p.range(of: #"^/Users/[^/]+"#, options: .regularExpression) else { return nil }
        return String(p[r])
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
                    .padding(.top, 16)
                }
                if loading {
                    ProgressView().tint(NewChannelStyle.secondary)
                        .frame(maxWidth: .infinity).padding(.top, 40)
                } else if let failure {
                    empty("exclamationmark.triangle", failure)
                } else if folders.isEmpty {
                    empty("folder", "No project folders on the server. Type a folder's full path above.")
                } else if shown.isEmpty {
                    empty("magnifyingglass", "No folder matches “\(query)”.")
                } else {
                    card {
                        ForEach(Array(shown.enumerated()), id: \.element.id) { i, f in
                            if i > 0 { divider }
                            row(f, title: f.name, glyph: f.git ? "arrow.triangle.branch" : "folder")
                        }
                    }
                    .padding(.top, 16)
                }
            }
            .padding(.horizontal, 16)
            .padding(.top, 8)
            .padding(.bottom, 24)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(NewChannelStyle.sheet)
        .navigationTitle("Folder")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.visible, for: .navigationBar)
        .task { await load() }
    }

    private var search: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 16))
                .foregroundStyle(NewChannelStyle.chevron)
            TextField("", text: $query, prompt: Text(folders.count > 8 || failure != nil || folders.isEmpty
                                                     ? "Search, or type a path" : "Type a path")
                .foregroundStyle(NewChannelStyle.chevron))
                .font(.system(size: 17))
                .foregroundStyle(NewChannelStyle.label)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .focused($searching)
                .accessibilityIdentifier("folderSearch")
        }
        .padding(.horizontal, 16)
        .frame(height: 44)
        .background(Capsule().fill(NewChannelStyle.card))
    }

    private func row(_ f: ProjectFolder, title: String, glyph: String) -> some View {
        Button { choose(f) } label: {
            HStack(spacing: 0) {
                Image(systemName: glyph)
                    .font(.system(size: 18))
                    .foregroundStyle(NewChannelStyle.icon)
                    .frame(width: 32)
                    .padding(.leading, 16)
                    .padding(.trailing, 5)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.system(size: 17))
                        .foregroundStyle(NewChannelStyle.label)
                        .lineLimit(1)
                    Text(NewChannelRules.short(f.path))
                        .font(.system(size: 13))
                        .foregroundStyle(NewChannelStyle.secondary)
                        .lineLimit(1)
                        .truncationMode(.head)
                }
                Spacer(minLength: 8)
                if selected?.path == f.path {
                    Image(systemName: "checkmark")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(Theme.accent)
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
            Image(systemName: glyph)
                .font(.system(size: 26))
                .foregroundStyle(NewChannelStyle.chevron)
            Text(text)
                .font(.system(size: 15))
                .foregroundStyle(NewChannelStyle.secondary)
                .multilineTextAlignment(.center)
                .accessibilityIdentifier("folderEmpty")
        }
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 24)
        .padding(.top, 36)
    }

    private func card<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        VStack(spacing: 0, content: content)
            .background(RoundedRectangle(cornerRadius: NewChannelStyle.radius, style: .continuous).fill(NewChannelStyle.card))
    }

    private var divider: some View {
        Rectangle().fill(NewChannelStyle.divider).frame(height: 1)
            .padding(.leading, 53).padding(.trailing, 20)
    }

    private func load() async {
        loading = true
        defer { loading = false }
        do {
            folders = try await api.folders()
            failure = nil
        } catch let e as APIError where e.status == 404 {
            failure = "This server can't list folders yet. Type a folder's full path above."
        } catch {
            failure = "Couldn't load the folders: \(error.localizedDescription) Type a folder's full path above."
        }
    }
}
