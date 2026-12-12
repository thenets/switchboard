import SwiftUI

// Adding a machine: the CLI's steps (docs/machines.md §2.2) in a sheet,
// each pushed inside it: target and key, authorize the key, trust the host
// key (W7), connect and probe, folders. docs/design/sessions.md §6d.

enum MachineAddStep: Hashable { case authorize, trust, check, folders }

struct MachineAddSheet: View {
    let model: MachinesModel
    /// After Save, with the machine's name. The sheet has dismissed itself.
    let done: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var path: [MachineAddStep] = []
    @State private var suggestions: [MachineSuggestion] = []
    @State private var name = ""
    @State private var host = ""
    @State private var port = "22"
    @State private var user = ""
    @State private var key = MachineKeyChoice()
    @State private var roots: [String] = ["~/work"]
    /// The machine once POST /machines saved it.
    @State private var created: String?
    @State private var busy = false
    @State private var error: String?
    @State private var checked = false
    @State private var askCancel = false

    private var taken: [String] { model.machines.map(\.name).filter { $0 != created } }
    private var machine: Machine? { created.flatMap { model.machine($0) } }

    var body: some View {
        NavigationStack(path: $path) {
            target
                .navigationDestination(for: MachineAddStep.self) { step in
                    Group {
                        switch step {
                        case .authorize: authorize
                        case .trust: trust
                        case .check: check
                        case .folders: folders
                        }
                    }
                    .onAppear { error = nil }
                }
        }
        // The accent is not a button colour (README, principle 3).
        .tint(Theme.textPrimary)
        .presentationDetents([.large])
        .presentationBackground(Theme.sheet)
        .interactiveDismissDisabled(busy || created != nil)
        .preferredColorScheme(.dark)
        .task { suggestions = await model.suggestions() }
        .alert("\(created ?? "") is saved on the server", isPresented: $askCancel) {
            Button("Keep it") { dismiss() }
            Button("Remove it", role: .destructive) {
                Task {
                    if let created { try? await model.remove(created, uninstall: false, deleteLogs: false) }
                    dismiss()
                }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Keep it to finish later from Machines, or remove its configuration?")
        }
        .accessibilityIdentifier("machineAddSheet")
    }

    // MARK: chrome

    private func page<C: View>(_ title: String, next: String, enabled: Bool, action: @escaping () -> Void,
                               @ViewBuilder _ content: () -> C) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                content()
                if let error {
                    Text(error)
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.destructive)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
                        .padding(.top, Theme.space12)
                        .accessibilityIdentifier("machineAddError")
                        .transaction { $0.animation = nil }
                }
                Color.clear.frame(height: 30)
            }
            .disabled(busy)
        }
        .scrollDismissesKeyboard(.interactively)
        .scrollBounceBehavior(.basedOnSize)
        .background(Theme.sheet)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel") { if created != nil { askCancel = true } else { dismiss() } }
                    .disabled(busy)
                    .accessibilityIdentifier("machineAddCancel")
            }
            ToolbarItem(placement: .confirmationAction) {
                Button(action: action) {
                    if busy { ProgressView() } else { Text(next) }
                }
                .disabled(!enabled || busy)
                .accessibilityIdentifier("machineAddNext")
            }
        }
    }

    private func note(_ text: String, error: Bool = false) -> some View {
        Text(text)
            .typeStyle(Typography.footnote)
            .foregroundStyle(error ? Theme.destructive : Theme.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
            .padding(.top, Theme.space8)
            .transaction { $0.animation = nil }
    }

    private func paragraph(_ text: String) -> some View {
        Text(text).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
    }

    private func run(_ body: @escaping () async throws -> Void) {
        Task {
            busy = true
            error = nil
            defer { busy = false }
            do { try await body() } catch { self.error = error.localizedDescription }
        }
    }

    // MARK: 1. target and key

    private var nameProblem: String? { MachineRules.nameProblem(name, taken: taken) }
    private var targetValid: Bool {
        MachineRules.validTarget(name: name, host: host, port: port, user: user, taken: taken) && key.valid
    }

    private var target: some View {
        page("New machine", next: "Next", enabled: created != nil || targetValid, action: submitTarget) {
            if !suggestions.isEmpty && created == nil {
                MachineSectionLabel(text: "From your server's SSH config", top: Theme.space16)
                MachineCard {
                    ForEach(Array(suggestions.enumerated()), id: \.element.id) { i, s in
                        if i > 0 { MachineSeparator(leading: Theme.groupPadH + 30) }
                        Button { fill(s) } label: {
                            HStack(spacing: Theme.space12) {
                                Image(systemName: "text.badge.plus").font(.system(size: 16)).foregroundStyle(Theme.iconSecondary)
                                    .frame(width: 18)
                                Text(s.name).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                                Text("— \(s.user.isEmpty ? "" : s.user + "@")\(s.host)\(s.port == 22 ? "" : ":\(s.port)")")
                                    .typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54).contentShape(Rectangle())
                        }
                        .buttonStyle(RowDim())
                        .accessibilityIdentifier("suggestion-\(s.name)")
                    }
                }
            }
            MachineSectionLabel(text: "Machine", top: suggestions.isEmpty || created != nil ? Theme.space16 : 28)
            MachineCard {
                MachineField(label: "Name", text: $name, prompt: "lab", id: "addName")
                    .onChange(of: name) { _, typed in
                        let v = MachineRules.normalize(typed)
                        if v != typed { name = v }
                    }
                MachineSeparator()
                MachineField(label: "Host", text: $host, prompt: "192.168.50.20", id: "addHost")
                MachineSeparator()
                MachineField(label: "Port", text: $port, prompt: "22", id: "addPort", numeric: true)
                MachineSeparator()
                MachineField(label: "User", text: $user, prompt: "luiz", id: "addUser")
            }
            .disabled(created != nil)
            note(created != nil ? "Saved on the server. Change it later from the machine's page."
                 : nameProblem ?? MachineRules.nameRule, error: created == nil && nameProblem != nil)
                .accessibilityIdentifier("addNameCaption")
            MachineSectionLabel(text: "Key")
            MachineKeyCard(choice: $key).disabled(created != nil)
        }
    }

    private func fill(_ s: MachineSuggestion) {
        name = MachineRules.normalize(s.name)
        host = s.host
        port = String(s.port)
        user = s.user
        if let f = s.identity_file, !f.isEmpty { key = MachineKeyChoice(path: NewChannelRules.short(f), isDefault: false) }
    }

    private func submitTarget() {
        if created != nil { path = [.authorize]; return }
        guard targetValid, let p = Int(port) else { return }
        run {
            let m = try await model.add(MachineAddBody(name: name, host: host.trimmingCharacters(in: .whitespaces), port: p,
                                                       user: user.trimmingCharacters(in: .whitespaces), key: key.sent, roots: []))
            created = m.name
            path = [.authorize]
        }
    }

    // MARK: 2. authorize the key

    private var authorize: some View {
        page("Authorize the key", next: "Next", enabled: true, action: { path.append(.trust) }) {
            if let m = machine {
                paragraph(MachineText.authorize(m))
                    .padding(.top, Theme.space16)
                    .accessibilityIdentifier("authorizeText")
                if let k = m.public_key, !k.isEmpty {
                    MachineCodeBlock(text: k, share: true, id: "publicKey")
                        .padding(.horizontal, Theme.marginScreen)
                        .padding(.top, Theme.space16)
                } else {
                    note("The server couldn't read the key's public half. Is there a .pub file next to it?", error: true)
                }
                note("One line. Switchboard never copies the key itself: the private half stays on the server.")
            }
        }
    }

    // MARK: 3. trust the host key

    private var trusted: Bool { machine.map { ($0.fingerprint ?? "") != "" && ($0.pending_fingerprint ?? "") == "" } ?? false }

    private var trust: some View {
        page("Trust the host key", next: trusted ? "Next" : "Trust",
             enabled: trusted || machine?.pending_fingerprint?.isEmpty == false, action: submitTrust) {
            if let m = machine {
                paragraph(trusted ? "Trusted. This fingerprint is pinned: if it ever changes, the connection stops."
                          : "Check that this fingerprint is the machine's before you trust it.")
                    .padding(.top, Theme.space16)
                    .accessibilityIdentifier("trustText")
                if let fp = trusted ? m.fingerprint : m.pending_fingerprint, !fp.isEmpty {
                    MachineCodeBlock(text: fp, id: "fingerprint")
                        .padding(.horizontal, Theme.marginScreen)
                        .padding(.top, Theme.space16)
                    if !trusted {
                        note("On the machine, `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` prints it.")
                    }
                } else {
                    note("The server couldn't fetch its host key: is the machine on, and is SSH on?", error: true)
                    HStack {
                        OutlinePill(title: "Try again", busy: busy) {
                            run {
                                do { _ = try await model.trust(m.name, fingerprint: "") } catch {}
                                await model.load()
                            }
                        }
                        Spacer()
                    }
                    .padding(.horizontal, Theme.marginScreen + Theme.groupPadH).padding(.top, Theme.space12)
                }
            }
        }
    }

    private func submitTrust() {
        guard let m = machine else { return }
        if trusted { path.append(.check); return }
        let fp = m.pending_fingerprint ?? ""
        run {
            _ = try await model.trust(m.name, fingerprint: fp)
            path.append(.check)
        }
    }

    // MARK: 4. connect and probe

    private var check: some View {
        page("Check", next: "Next", enabled: checked && !busy, action: { path.append(.folders) }) {
            if let m = machine {
                if busy && !checked {
                    VStack(spacing: Theme.space12) {
                        ProgressView().tint(Theme.textSecondary)
                        Text("Connecting to \(m.name)…").typeStyle(Typography.callout).foregroundStyle(Theme.textSecondary)
                        Text("The first time, the server copies Switchboard's layer there.")
                            .typeStyle(Typography.footnote).foregroundStyle(Theme.textTertiary)
                    }
                    .frame(maxWidth: .infinity).padding(.top, 48)
                    .accessibilityIdentifier("checkConnecting")
                } else {
                    checklist(m)
                }
            }
        }
        .task {
            guard !checked, let m = machine else { return }
            busy = true
            error = nil
            do { _ = try await model.check(m.name) } catch { self.error = error.localizedDescription }
            busy = false
            checked = true
        }
    }

    @ViewBuilder
    private func checklist(_ m: Machine) -> some View {
        if m.status == .keyRefused {
            paragraph("\(m.name) doesn't accept the key yet. Add this line to \(m.authorized_keys ?? "~/.ssh/authorized_keys") for \(m.user), then check again.")
                .padding(.top, Theme.space16)
                .accessibilityIdentifier("checkRefused")
            if let k = m.public_key {
                MachineCodeBlock(text: k, share: true, id: "publicKey").padding(.horizontal, Theme.marginScreen).padding(.top, Theme.space12)
            }
        } else if m.status != .online {
            paragraph(MachineText.rowDetail(m) + (m.reason.map { ": \($0)" } ?? ""))
                .padding(.top, Theme.space16)
        }
        if m.status == .online || m.probed != nil {
            MachineSectionLabel(text: "Found on \(m.name)", top: Theme.space16)
            MachineCard {
                HStack(spacing: Theme.space12) {
                    Image(systemName: "checkmark.circle").font(.system(size: 17)).foregroundStyle(Theme.success)
                    Text(MachineText.platform(m) ?? "Unknown system").typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                    Spacer()
                }
                .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54)
                .accessibilityIdentifier("checkPlatform")
                ForEach(m.harnesses ?? [], id: \.name) { h in
                    MachineSeparator()
                    MachineHarnessRow(harness: h)
                }
                MachineSeparator()
                MachineGitRow(git: m.git)
            }
            if m.agents.isEmpty {
                note("No agents here yet. It can still be added; it just has none to offer.")
            }
        }
        let fixes = m.fixes
        if !fixes.isEmpty {
            MachineSectionLabel(text: "Needs you")
            ForEach(fixes) { w in
                MachineCard {
                    VStack(alignment: .leading, spacing: Theme.space12) {
                        Text(w.text).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary).fixedSize(horizontal: false, vertical: true)
                        MachineCodeBlock(text: w.fix ?? "", id: "fix-\(w.id)")
                        Text("Run it on \(m.name) yourself: Switchboard never runs it.")
                            .typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    }
                    .padding(Theme.groupPadH)
                }
                .padding(.bottom, Theme.space12)
            }
        }
        let warns = m.plainWarnings
        if !warns.isEmpty {
            MachineSectionLabel(text: "Warnings", top: fixes.isEmpty ? 28 : Theme.space16)
            MachineCard {
                ForEach(Array(warns.enumerated()), id: \.element.id) { i, w in
                    if i > 0 { MachineSeparator() }
                    HStack(spacing: Theme.space12) {
                        Text(w.text).typeStyle(Typography.subhead)
                            .foregroundStyle(w.isAcked ? Theme.textTertiary : Theme.textPrimary)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 0)
                        if !w.isAcked {
                            OutlinePill(title: "Got it") { Task { try? await model.ack(m.name, w.id) } }
                                .accessibilityIdentifier("ack-\(w.id)")
                        }
                    }
                    .padding(.horizontal, Theme.groupPadH).padding(.vertical, Theme.space12)
                }
            }
        }
        HStack {
            OutlinePill(title: "Check again", busy: busy) {
                run { _ = try await model.check(m.name) }
            }
            .accessibilityIdentifier("checkAgain")
            Spacer()
        }
        .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
        .padding(.top, Theme.space20)
    }

    // MARK: 5. folders

    private var rootsValid: Bool {
        !roots.contains { MachineRules.rootProblem($0)?.hasPrefix("A folder") == true }
    }

    private var folders: some View {
        page("Folders", next: "Save", enabled: rootsValid, action: save) {
            paragraph("Where sessions on \(created ?? "it") may work: one or more folders there.")
                .padding(.top, Theme.space16)
                .padding(.bottom, Theme.space16)
            MachineRootsEditor(roots: $roots, mac: machine?.os == "darwin")
        }
    }

    private func save() {
        guard let name = created else { return }
        run {
            let r = MachineRules.cleanRoots(roots)
            if r != (machine?.roots ?? []) { _ = try await model.edit(name, MachineEditBody(roots: r)) }
            dismiss()
            done(name)
        }
    }
}
