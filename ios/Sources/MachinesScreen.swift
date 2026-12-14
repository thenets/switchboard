import SwiftUI

// The Machines page (zooms from its row on the access page), a machine's
// page, its edit form and the remove flow: docs/design/sessions.md §6d,
// docs/machines.md §2, §7, §8. The add flow is MachineAdd.swift.

// MARK: - Shared pieces

/// A grouped card on `bg` (the access page's cards).
struct MachineCard<C: View>: View {
    @ViewBuilder var content: C
    var body: some View {
        VStack(alignment: .leading, spacing: 0) { content }
            .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.cardGrouped))
            .padding(.horizontal, Theme.marginScreen)
    }
}

struct MachineSectionLabel: View {
    let text: String
    var top: CGFloat = 28
    var body: some View {
        Text(text)
            .typeStyle(Typography.sectionLabel)
            .foregroundStyle(Theme.textSecondary)
            .padding(.leading, Theme.marginScreen + Theme.groupPadH)
            .padding(.top, top)
            .padding(.bottom, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The access page's outline pill: Got it, Check again, Trust.
struct OutlinePill: View {
    let title: String
    var busy = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            ZStack {
                Text(title).opacity(busy ? 0 : 1)
                if busy { ProgressView().controlSize(.small).tint(Theme.textPrimary) }
            }
            .typeStyle(Typography.bodyStrong)
            .foregroundStyle(Theme.textPrimary)
            .padding(.horizontal, 18)
            .frame(height: 30.3)
            .background(Capsule().fill(Theme.cardGrouped))
            .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
        }
        .buttonStyle(Pressable())
        .disabled(busy)
    }
}

/// A command, key or fingerprint, ready to copy (`codeBlock`, `monoCode`).
struct MachineCodeBlock: View {
    let text: String
    var share = false
    var id: String = "code"
    @State private var copied = false

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.space8) {
            Text(text)
                .typeStyle(Typography.monoCode)
                .foregroundStyle(Theme.textPrimary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier("\(id)-text")
            HStack(spacing: Theme.space8) {
                Spacer()
                if share {
                    ShareLink(item: text) {
                        Label("Share", systemImage: "square.and.arrow.up").labelStyle(.titleOnly)
                            .modifier(SmallPill())
                    }
                    .accessibilityIdentifier("\(id)-share")
                }
                Button {
                    UIPasteboard.general.string = text
                    withAnimation(Motion.fade) { copied = true }
                    Task {
                        try? await Task.sleep(for: .seconds(1.5))
                        withAnimation(Motion.fade) { copied = false }
                    }
                } label: {
                    Text(copied ? "Copied" : "Copy").modifier(SmallPill())
                }
                .buttonStyle(Pressable())
                .accessibilityIdentifier("\(id)-copy")
            }
        }
        .padding(.horizontal, Theme.space16)
        .padding(.vertical, Theme.space12)
        .background(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous).fill(Theme.codeBlock))
        .overlay(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous).strokeBorder(Theme.codeBlockRim, lineWidth: 1))
    }
}

private struct SmallPill: ViewModifier {
    func body(content: Content) -> some View {
        content
            .typeStyle(Typography.footnoteEmphasis)
            .foregroundStyle(Theme.textPrimary)
            .padding(.horizontal, 12)
            .frame(height: 26)
            .background(Capsule().fill(Theme.chip))
            .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
    }
}

/// The 40 pt tile with the OS glyph and the state dot on its corner.
struct MachineTile: View {
    let machine: Machine
    var body: some View {
        RoundedRectangle(cornerRadius: Theme.radiusTile + 1, style: .continuous)
            .fill(Theme.bg)
            .frame(width: 40, height: 40)
            .overlay(Image(systemName: MachineText.glyph(machine)).font(.system(size: 18)).foregroundStyle(Theme.iconPrimary))
            .overlay(alignment: .topTrailing) {
                let dot = MachineText.dot(machine)
                if dot != .none {
                    Circle().fill(dot == .online ? Theme.online : Theme.accentDot)
                        .frame(width: Theme.sizeBadge, height: Theme.sizeBadge)
                        .padding(1.75)
                        .background(Theme.cardGrouped, in: Circle())
                        .offset(x: 4.5, y: -4.5)
                        .accessibilityIdentifier("machineDot-\(machine.name)-\(dot == .online ? "online" : "needs")")
                }
            }
    }
}

/// A plain 54 pt row: a label and its value.
private struct ValueRow: View {
    let label: String
    let value: String
    var body: some View {
        HStack(spacing: Theme.space12) {
            Text(label).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
            Spacer(minLength: 8)
            Text(value).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                .lineLimit(2).multilineTextAlignment(.trailing).truncationMode(.middle)
        }
        .padding(.horizontal, Theme.groupPadH)
        .frame(minHeight: 54)
    }
}

struct MachineSeparator: View {
    var leading: CGFloat = Theme.groupPadH
    var body: some View {
        SeparatorLine().padding(.leading, leading).padding(.trailing, Theme.groupPadH)
    }
}

// MARK: - The Machines page

/// Every machine, its state, agents and warnings; + adds one.
struct MachinesPage: View {
    @Environment(\.scenePhase) private var scenePhase
    @Environment(SSHRenewal.self) private var ssh: SSHRenewal?
    let api: API
    let pairing: Pairing
    @Environment(\.dismiss) private var dismiss
    @State private var model: MachinesModel
    @State private var adding = false
    @State private var path: [String] = []
    @State private var enrollments: [ActionRequest] = []
    @State private var answeringEnrollment = false
    @State private var enrollmentError: String?

    init(api: API, pairing: Pairing, startAdding: Bool = false) {
        self.api = api
        self.pairing = pairing
        _model = State(initialValue: MachinesModel(api: api))
        _adding = State(initialValue: startAdding)
    }

    var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    if let ssh, ssh.supportsMachineEnrollment {
                        MachineSSHCard(api: api, pairing: pairing, renewal: ssh)
                    }
                    pendingEnrollments
                    content.padding(.top, 24)
                    Color.clear.frame(height: 30)
                }
            }
            .scrollIndicators(.hidden)
            .refreshable { await load() }
            .background(Theme.bg.ignoresSafeArea())
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: String.self) { name in
                MachineDetail(model: model, name: name)
            }
        }
        .tint(Theme.textPrimary)
        .preferredColorScheme(.dark)
        .presentationBackground(Theme.bg)
        .task(id: scenePhase) {
            guard scenePhase == .active else { return }
            await followEvents(api, live: !model.sample, when: {
                $0.type.hasPrefix("machine.") || $0.type.hasPrefix("request.")
            }) {
                await load()
            }
        }
        .sheet(isPresented: $adding) {
            if ssh?.supportsMachineEnrollment == true {
                MachineEnrollmentGuide(canEnrollPhone: ssh?.canEnroll == true)
            } else {
                MachineAddSheet(model: model) { name in
                    path = [name]
                }
            }
        }
        .accessibilityIdentifier("machinesPage")
    }

    private func load() async {
        async let machines: Void = model.load()
        if !model.sample, let requests = try? await api.actionRequests(), !Task.isCancelled {
            enrollments = ActionRequests.pending(requests).filter(\.isEnrollment)
        }
        await machines
    }

    @ViewBuilder
    private var pendingEnrollments: some View {
        if !enrollments.isEmpty {
            MachineSectionLabel(text: "Pending SSH approvals")
            MachineCard {
                ForEach(Array(enrollments.enumerated()), id: \.element.id) { index, request in
                    if index > 0 { MachineSeparator() }
                    DisclosureGroup {
                        Text(verbatim: ActionRequests.card(request))
                            .typeStyle(Typography.footnote)
                            .foregroundStyle(Theme.textSecondary)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.vertical, Theme.space12)
                        QuickReplies(options: [("Enroll account", true), ("Deny", false)],
                                     busy: answeringEnrollment) { allow in
                            await answer(request, allow: allow)
                        }
                    } label: {
                        Label {
                            VStack(alignment: .leading, spacing: Theme.space4) {
                                Text(request.target).typeStyle(Typography.bodyStrong)
                                Text("Review SSH access").typeStyle(Typography.subhead)
                                    .foregroundStyle(Theme.textSecondary)
                            }
                        } icon: {
                            Image(systemName: "key.horizontal")
                                .foregroundStyle(Theme.textSecondary)
                        }
                    }
                    .padding(Theme.groupPadH)
                    .accessibilityIdentifier("machineEnrollment-\(request.id)")
                }
            }
        }
        if let enrollmentError {
            Text(enrollmentError)
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.destructive)
                .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
                .padding(.top, Theme.space12)
        }
    }

    private func answer(_ request: ActionRequest, allow: Bool) async {
        guard !answeringEnrollment else { return }
        answeringEnrollment = true
        enrollmentError = nil
        defer { answeringEnrollment = false }
        do {
            try await api.answerRequest(request.id, allow: allow)
            enrollments.removeAll { $0.id == request.id }
        } catch {
            enrollmentError = error.localizedDescription
        }
        await load()
    }

    private var header: some View {
        ZStack {
            Text("Machines")
                .typeStyle(Typography.headline)
                .foregroundStyle(Theme.textOnSheetTitle)
            HStack {
                Button { dismiss() } label: {
                    Image(systemName: "chevron.left")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(Theme.iconPrimary)
                        .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                        .chromeGlass(Circle())
                }
                .buttonStyle(ChromePress())
                .accessibilityLabel("Back")
                .accessibilityIdentifier("machinesBack")
                Spacer()
                if !model.unavailable {
                    Button { adding = true } label: {
                        Image(systemName: "plus")
                            .font(.system(size: 17, weight: .medium))
                            .foregroundStyle(Theme.iconPrimary)
                            .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                            .chromeGlass(Circle())
                    }
                    .buttonStyle(ChromePress())
                    .accessibilityLabel("Add a machine")
                    .accessibilityIdentifier("machinesAdd")
                }
            }
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, 9)
    }

    @ViewBuilder
    private var content: some View {
        if !model.loaded {
            ProgressView().tint(Theme.textSecondary).frame(maxWidth: .infinity).padding(.top, 40)
        } else if model.machines.isEmpty {
            VStack(spacing: 10) {
                Image(systemName: "desktopcomputer").font(.system(size: 26)).foregroundStyle(Theme.iconTertiary)
                Text(model.failure ?? "No machines yet. Add one with +: the server reaches it over SSH and runs sessions there.")
                    .typeStyle(Typography.callout)
                    .foregroundStyle(Theme.textSecondary)
                    .multilineTextAlignment(.center)
                    .accessibilityIdentifier("machinesEmpty")
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, Theme.space24)
            .padding(.top, 36)
        } else {
            if let f = model.failure {
                Text(f).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                    .padding(.horizontal, Theme.marginScreen + Theme.groupPadH).padding(.bottom, 12)
            }
            MachineCard {
                ForEach(Array(model.machines.enumerated()), id: \.element.id) { i, m in
                    if i > 0 { MachineSeparator(leading: Theme.groupPadH + 53) }
                    NavigationLink(value: m.name) { row(m) }
                        .buttonStyle(RowDim())
                        .accessibilityIdentifier("machine-\(m.name)")
                }
            }
            Text("Machines run sessions for this server over SSH. Each uses its own login for the agents; no key or account is copied there.")
                .typeStyle(Typography.footnote)
                .foregroundStyle(Theme.textSecondary)
                .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
                .padding(.top, Theme.space8)
        }
    }

    private func row(_ m: Machine) -> some View {
        HStack(spacing: 0) {
            MachineTile(machine: m)
            VStack(alignment: .leading, spacing: 2) {
                Text(m.name).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                Text(MachineText.rowDetail(m))
                    .typeStyle(Typography.subhead)
                    .foregroundStyle(Theme.textSecondary)
                    .lineLimit(2)
                    .multilineTextAlignment(.leading)
                    .accessibilityIdentifier("machineDetail-\(m.name)")
            }
            .padding(.leading, 13)
            Spacer(minLength: 8)
            Image(systemName: "chevron.right")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(Theme.iconSecondary)
        }
        .opacity(m.status.isStale ? Theme.staleOpacity : 1)
        .padding(.horizontal, Theme.groupPadH)
        .frame(minHeight: 72)
        .contentShape(Rectangle())
    }
}

private struct MachineSSHCard: View {
    let api: API
    let pairing: Pairing
    let renewal: SSHRenewal

    private var nextAction: String? {
        if renewal.confirmation != nil { return "Check confirmation" }
        if renewal.canEnroll { return "Enroll this iPhone" }
        if renewal.isSigningPhone(pairing) { return "Renew certificate" }
        return nil
    }

    var body: some View {
        MachineSectionLabel(text: "SSH access")
        MachineCard {
            VStack(alignment: .leading, spacing: Theme.space12) {
                Label {
                    VStack(alignment: .leading, spacing: Theme.space4) {
                        Text(statusTitle).typeStyle(Typography.bodyStrong)
                        if let expiry = renewal.expiry {
                            Text(expiry > .now ? "Expires \(expiry.formatted(date: .abbreviated, time: .shortened))"
                                 : "Expired \(expiry.formatted(date: .abbreviated, time: .shortened))")
                                .typeStyle(Typography.subhead)
                                .foregroundStyle(Theme.textSecondary)
                        }
                    }
                } icon: {
                    Image(systemName: "lock.shield")
                        .foregroundStyle(renewal.expiry.map { $0 > .now } == true ? Theme.online : Theme.textSecondary)
                }
                if let confirmation = renewal.confirmation {
                    Text("Run `switchboard ssh-confirm` on the Mac. Compare its device and CA fingerprint before copying the confirmation command.")
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textSecondary)
                    LabeledContent("Device", value: confirmation.device)
                        .typeStyle(Typography.footnote)
                    Text(confirmation.fingerprint)
                        .typeStyle(Typography.monoCode)
                        .foregroundStyle(Theme.textSecondary)
                        .textSelection(.enabled)
                        .accessibilityLabel("CA fingerprint \(confirmation.fingerprint)")
                    MachineCodeBlock(text: confirmation.command, id: "ssh-confirm")
                    Button("Send confirmation again") { renewal.start(api, pairing, enroll: true) }
                        .typeStyle(Typography.footnoteEmphasis)
                        .disabled(renewal.busy)
                } else if renewal.canEnroll {
                    Text("Use this iPhone to issue 24-hour SSH certificates with Face ID or Touch ID.")
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.textSecondary)
                }
                if let message = renewal.message, renewal.canEnroll || renewal.isSigningPhone(pairing) {
                    Text(message)
                        .typeStyle(Typography.footnote)
                        .foregroundStyle(Theme.destructive)
                }
                if let nextAction {
                    OutlinePill(title: nextAction, busy: renewal.busy) {
                        renewal.start(api, pairing, enroll: renewal.canEnroll && renewal.confirmation == nil)
                    }
                    .accessibilityIdentifier("machineSSHAction")
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(Theme.groupPadH)
        }
        .accessibilityIdentifier("machineSSHAccess")
    }

    private var statusTitle: String {
        if renewal.confirmation != nil { return "Waiting for Mac confirmation" }
        if renewal.canEnroll { return "Set up this iPhone" }
        if !renewal.isSigningPhone(pairing) { return "Another device signs for this server" }
        if let expiry = renewal.expiry { return expiry > .now ? "SSH certificate active" : "SSH certificate expired" }
        return "SSH certificate needed"
    }
}

private struct MachineEnrollmentGuide: View {
    @Environment(\.dismiss) private var dismiss
    let canEnrollPhone: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Add a machine").typeStyle(Typography.headline)
                Spacer()
                Button("Done") { dismiss() }
            }
            if canEnrollPhone {
                Text("Enroll a signing iPhone in Access → Machine SSH first.")
            }
            Text("Ask the main session to add the machine. Its request will appear under Pending SSH approvals here.")
            Text("To use an existing key or password yourself, run `switchboard machines add --help` on the Mac server.")
                .textSelection(.enabled)
        }
        .padding(Theme.marginScreen)
        .foregroundStyle(Theme.textPrimary)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .presentationDetents([.medium])
        .presentationBackground(Theme.bg)
    }
}

// MARK: - A machine's page

/// The questions Remove asks, in order (machines.md §2.2), and the W8 confirmation.
private enum MachineAsk: Identifiable {
    case uninstall, logs, offline, trustNew
    var id: Self { self }
}

struct MachineDetail: View {
    let model: MachinesModel
    let name: String
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var busy: String?
    @State private var error: String?
    @State private var ask: MachineAsk?
    @State private var editing = false

    private var m: Machine? { model.machine(name) }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if let m {
                    if let error {
                        Text(error).typeStyle(Typography.footnote).foregroundStyle(Theme.destructive)
                            .padding(.horizontal, Theme.marginScreen + Theme.groupPadH).padding(.top, Theme.space12)
                            .accessibilityIdentifier("machineError")
                    }
                    stateCard(m).padding(.top, Theme.space16)
                    needsYou(m)
                    warnings(m)
                    agents(m)
                    folders(m)
                    connection(m)
                    actions(m)
                } else {
                    Text("\(name) was removed.").typeStyle(Typography.callout).foregroundStyle(Theme.textSecondary)
                        .frame(maxWidth: .infinity).padding(.top, 40)
                }
                Color.clear.frame(height: 30)
            }
        }
        .scrollIndicators(.hidden)
        .refreshable { await model.load() }
        .background(Theme.bg.ignoresSafeArea())
        .navigationTitle(name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.visible, for: .navigationBar)
        .navigationDestination(isPresented: $editing) {
            if let m { MachineEditForm(model: model, machine: m) }
        }
        .alert(item: $ask) { a in alert(a) }
        .accessibilityIdentifier("machineDetail")
    }

    // MARK: sections

    private func stateCard(_ m: Machine) -> some View {
        MachineCard {
            HStack(alignment: .top, spacing: 13) {
                MachineTile(machine: m)
                VStack(alignment: .leading, spacing: 3) {
                    Text(stateTitle(m)).typeStyle(Typography.bodyStrong).foregroundStyle(Theme.textPrimary)
                        .accessibilityIdentifier("machineState")
                    Text(m.address).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                    let facts = [MachineText.platform(m), m.node_version.map { "sb-node \($0)" }].compactMap { $0 }
                    if !facts.isEmpty {
                        Text(facts.joined(separator: " · ")).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                    }
                    if let r = m.reason, !r.isEmpty, m.status != .online {
                        Text(r).typeStyle(Typography.footnote).foregroundStyle(Theme.textTertiary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if m.status.isStale {
                        Text("Sessions keep running there; they come back when it does.")
                            .typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                Spacer(minLength: 0)
                if m.status == .connecting { ProgressView().tint(Theme.textSecondary) }
            }
            .padding(Theme.groupPadH)
        }
    }

    private func stateTitle(_ m: Machine) -> String {
        switch m.status {
        case .online:
            return "Online" + (m.lastHeard.map { " · heard \(Ago.text($0, now: Date()))" } ?? "")
        case .reconnecting: return "\(m.name): " + MachineText.lost(m).prefix(1).lowercased() + MachineText.lost(m).dropFirst()
        default: return MachineText.rowDetail(m)
        }
    }

    @ViewBuilder
    private func needsYou(_ m: Machine) -> some View {
        let fixes = m.fixes
        if m.status.needsYou || !fixes.isEmpty {
            MachineSectionLabel(text: m.status == .hostKeyChanged ? "Connection stopped" : "Needs you")
            VStack(spacing: Theme.space12) {
                switch m.status {
                case .untrusted: trustCard(m)
                case .hostKeyChanged: changedCard(m)
                case .keyRefused: refusedCard(m)
                default: EmptyView()
                }
                if m.status != .hostKeyChanged {
                    ForEach(fixes) { w in fixCard(m, w) }
                }
            }
        }
    }

    private func paragraph(_ text: String) -> some View {
        Text(text).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func smallLabel(_ text: String) -> some View {
        Text(text).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary)
    }

    private func trustCard(_ m: Machine) -> some View {
        MachineCard {
            VStack(alignment: .leading, spacing: Theme.space12) {
                paragraph("Check that this fingerprint is the machine's before you trust it.")
                if let fp = m.pending_fingerprint, !fp.isEmpty {
                    MachineCodeBlock(text: fp, id: "fingerprint")
                    OutlinePill(title: "Trust", busy: busy == "trust") { run("trust") { _ = try await model.trust(name, fingerprint: fp) } }
                        .accessibilityIdentifier("machineTrust")
                } else {
                    smallLabel("The server couldn't fetch its host key yet: is the machine on, and is SSH on?")
                    OutlinePill(title: "Try again", busy: busy == "scan") { run("scan") { try await rescan() } }
                }
            }
            .padding(Theme.groupPadH)
        }
    }

    private func changedCard(_ m: Machine) -> some View {
        MachineCard {
            VStack(alignment: .leading, spacing: Theme.space12) {
                paragraph("The machine's identity changed: a reinstall, or someone in the middle. Connection stopped.")
                    .accessibilityIdentifier("machineW8")
                smallLabel("Trusted")
                MachineCodeBlock(text: m.fingerprint ?? "—", id: "fingerprintOld")
                smallLabel("Now")
                if let fp = m.pending_fingerprint, !fp.isEmpty {
                    MachineCodeBlock(text: fp, id: "fingerprintNew")
                    OutlinePill(title: "Trust the new key", busy: busy == "trust") { ask = .trustNew }
                        .accessibilityIdentifier("machineTrustNew")
                } else {
                    smallLabel("The server couldn't read the new key yet.")
                    OutlinePill(title: "Try again", busy: busy == "scan") { run("scan") { try await rescan() } }
                }
            }
            .padding(Theme.groupPadH)
        }
    }

    private func refusedCard(_ m: Machine) -> some View {
        MachineCard {
            VStack(alignment: .leading, spacing: Theme.space12) {
                paragraph("\(m.name) doesn't accept the server's key. Add it there again:")
                if let k = m.public_key, !k.isEmpty {
                    MachineCodeBlock(text: k, share: true, id: "publicKey")
                }
                smallLabel(MachineText.authorize(m))
                OutlinePill(title: "Check again", busy: busy == "check") { check() }
            }
            .padding(Theme.groupPadH)
        }
    }

    private func fixCard(_ m: Machine, _ w: MachineWarning) -> some View {
        MachineCard {
            VStack(alignment: .leading, spacing: Theme.space12) {
                paragraph(w.text)
                MachineCodeBlock(text: w.fix ?? "", id: "fix-\(w.id)")
                smallLabel("Run it on \(m.name) yourself: Switchboard never runs it. Then check again.")
                HStack(spacing: Theme.space8) {
                    OutlinePill(title: "Check again", busy: busy == "check") { check() }
                        .accessibilityIdentifier("fixCheck-\(w.id)")
                    if !w.isAcked {
                        OutlinePill(title: "Got it") { ack(w.id) }
                            .accessibilityIdentifier("ack-\(w.id)")
                    }
                }
            }
            .padding(Theme.groupPadH)
        }
    }

    @ViewBuilder
    private func warnings(_ m: Machine) -> some View {
        let list = m.plainWarnings
        if !list.isEmpty {
            MachineSectionLabel(text: "Warnings")
            MachineCard {
                ForEach(Array(list.enumerated()), id: \.element.id) { i, w in
                    if i > 0 { MachineSeparator() }
                    HStack(alignment: .center, spacing: Theme.space12) {
                        Text(w.text)
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(w.isAcked ? Theme.textTertiary : Theme.textPrimary)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("warning-\(w.id)")
                        Spacer(minLength: 0)
                        if !w.isAcked {
                            OutlinePill(title: "Got it") { ack(w.id) }
                                .accessibilityIdentifier("ack-\(w.id)")
                        }
                    }
                    .padding(.horizontal, Theme.groupPadH)
                    .padding(.vertical, Theme.space12)
                    .transition(.opacity)
                }
            }
        }
    }

    @ViewBuilder
    private func agents(_ m: Machine) -> some View {
        MachineSectionLabel(text: "Agents")
        MachineCard {
            if let hs = m.harnesses, !hs.isEmpty {
                ForEach(Array(hs.enumerated()), id: \.element.name) { i, h in
                    if i > 0 { MachineSeparator() }
                    MachineHarnessRow(harness: h)
                }
                MachineSeparator()
                MachineGitRow(git: m.git)
                MachineSeparator()
                defaultHarness(m, hs)
            } else {
                Text(m.probed == nil ? "Not probed yet: what's there shows once it connects." : "No agents found.")
                    .typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                    .padding(Theme.groupPadH)
            }
        }
    }

    /// Default: the harness a session here runs when none is named.
    private func defaultHarness(_ m: Machine, _ hs: [MachineHarness]) -> some View {
        let current = m.default_harness.flatMap { d in hs.first { $0.name == d } }
        return HStack(spacing: Theme.space12) {
            Text("Default").typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
            Spacer(minLength: Theme.space8)
            Menu {
                ForEach(hs, id: \.name) { h in
                    Button(h.title) { run("default") { try await model.setDefaultHarness(name, h.name) } }
                }
            } label: {
                HStack(spacing: 6) {
                    Text(current?.title ?? m.default_harness ?? "Server's default")
                        .typeStyle(Typography.body).foregroundStyle(Theme.textSecondary).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(.system(size: 12, weight: .semibold)).foregroundStyle(Theme.iconTertiary)
                }
            }
            .disabled(busy == "default")
            .accessibilityIdentifier("machineDefaultHarness")
        }
        .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54)
    }

    @ViewBuilder
    private func folders(_ m: Machine) -> some View {
        MachineSectionLabel(text: "Folders")
        MachineCard {
            if m.roots.isEmpty {
                Text("None yet: sessions need a folder root here.")
                    .typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary).padding(Theme.groupPadH)
            }
            ForEach(Array(m.roots.enumerated()), id: \.element) { i, r in
                if i > 0 { MachineSeparator() }
                HStack(spacing: Theme.space12) {
                    Image(systemName: "folder").font(.system(size: 16)).foregroundStyle(Theme.iconSecondary)
                    Text(r).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                    Spacer()
                }
                .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54)
            }
        }
    }

    @ViewBuilder
    private func connection(_ m: Machine) -> some View {
        MachineSectionLabel(text: "Connection")
        MachineCard {
            ValueRow(label: "Host", value: m.host)
            MachineSeparator()
            ValueRow(label: "Port", value: String(m.port))
            MachineSeparator()
            ValueRow(label: "User", value: m.user)
            MachineSeparator()
            ValueRow(label: "Key", value: NewChannelRules.short(m.key) + (m.usesDefaultKey ? " (default)" : ""))
            if let fp = m.fingerprint, !fp.isEmpty, m.status != .hostKeyChanged {
                MachineSeparator()
                ValueRow(label: "Host key", value: fp)
            }
            MachineSeparator()
            Button { editing = true } label: {
                Text("Edit").typeStyle(Typography.body).foregroundStyle(Theme.link)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54)
                    .contentShape(Rectangle())
            }
            .buttonStyle(RowDim())
            .accessibilityIdentifier("machineEdit")
        }
    }

    private func actions(_ m: Machine) -> some View {
        VStack(spacing: Theme.space12) {
            if m.status != .hostKeyChanged {
                HStack {
                    OutlinePill(title: "Check again", busy: busy == "check") { check() }
                        .accessibilityIdentifier("machineCheck")
                    Spacer()
                }
                .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
            }
            MachineCard {
                Button { startRemove(m) } label: {
                    HStack {
                        Text("Remove machine").typeStyle(Typography.body).foregroundStyle(Theme.destructive)
                        Spacer()
                        if busy == "remove" { ProgressView().tint(Theme.textSecondary) }
                    }
                    .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54).contentShape(Rectangle())
                }
                .buttonStyle(RowDim())
                .disabled(busy == "remove")
                .accessibilityIdentifier("machineRemove")
            }
        }
        .padding(.top, 28)
    }

    // MARK: work

    private func run(_ what: String, _ body: @escaping () async throws -> Void) {
        Task {
            busy = what
            error = nil
            defer { busy = nil }
            do { try await body() } catch { self.error = error.localizedDescription }
        }
    }

    private func check() { run("check") { _ = try await model.check(name) } }

    private func ack(_ id: String) { run("ack-\(id)") { try await model.ack(name, id) } }

    /// Trust with no pending key: the server scans and answers the fingerprint to check.
    private func rescan() async throws {
        if model.sample { return }
        do { _ = try await model.trust(name, fingerprint: "") } catch {}
        await model.load()
    }

    private func startRemove(_ m: Machine) {
        ask = m.status == .online ? .uninstall : .offline
    }

    private func remove(uninstall: Bool, deleteLogs: Bool) {
        run("remove") {
            do {
                try await model.remove(name, uninstall: uninstall, deleteLogs: deleteLogs)
                dismiss()
            } catch let e where MachineRules.isOffline(e.localizedDescription) {
                ask = .offline
            }
        }
    }

    private func alert(_ a: MachineAsk) -> Alert {
        switch a {
        case .uninstall:
            return Alert(title: Text("Also stop all sessions on \(name) and uninstall Switchboard's layer there?"),
                         message: Text("No leaves everything on \(name) running and in place. Either way, this server stops using it."),
                         primaryButton: .default(Text("Yes, stop and uninstall")) {
                             DispatchQueue.main.async { ask = .logs }
                         },
                         secondaryButton: .default(Text("No, leave them running")) {
                             remove(uninstall: false, deleteLogs: false)
                         })
        case .logs:
            return Alert(title: Text("Keep the session logs on \(name), or delete them?"),
                         message: Text("Delete removes Switchboard's whole folder there."),
                         primaryButton: .default(Text("Keep logs")) { remove(uninstall: true, deleteLogs: false) },
                         secondaryButton: .destructive(Text("Delete logs")) { remove(uninstall: true, deleteLogs: true) })
        case .offline:
            return Alert(title: Text("Can't reach \(name)"),
                         message: Text("So nothing there can be stopped or removed now. Remove only its configuration from this server?"),
                         primaryButton: .destructive(Text("Remove configuration")) { remove(uninstall: false, deleteLogs: false) },
                         secondaryButton: .cancel())
        case .trustNew:
            let fp = model.machine(name)?.pending_fingerprint ?? ""
            return Alert(title: Text("Trust the new key of \(name)?"),
                         message: Text("Only if you know why it changed, like a reinstall. Its fingerprint is \(fp)."),
                         primaryButton: .destructive(Text("Trust the new key")) {
                             run("trust") { _ = try await model.trust(name, fingerprint: fp) }
                         },
                         secondaryButton: .cancel())
        }
    }
}

/// A harness found or missing, with its docs link (machines.md §4).
struct MachineHarnessRow: View {
    let harness: MachineHarness
    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(alignment: .top, spacing: Theme.space12) {
            Image(systemName: harness.found ? "checkmark.circle" : "xmark.circle")
                .font(.system(size: 17))
                .foregroundStyle(harness.found && harness.logged_in != "no" ? Theme.success : Theme.iconTertiary)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(harness.title).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                    if harness.found {
                        Text([harness.version, MachineText.loggedIn(harness)].compactMap { $0 }.joined(separator: " · "))
                            .typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                    }
                }
                if let msg = harness.message, !msg.isEmpty {
                    Text(msg).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let l = harness.link, let url = URL(string: l) {
                    Button { openURL(url) } label: {
                        HStack(spacing: 3) {
                            Text(url.host() ?? l)
                            Image(systemName: "arrow.up.right").font(.system(size: 11))
                        }
                        .typeStyle(Typography.subhead)
                        .foregroundStyle(Theme.link)
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("docs-\(harness.name)")
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Theme.groupPadH)
        .padding(.vertical, Theme.space12)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("harness-\(harness.name)")
    }
}

struct MachineGitRow: View {
    let git: Bool
    var body: some View {
        HStack(alignment: .top, spacing: Theme.space12) {
            Image(systemName: git ? "checkmark.circle" : "xmark.circle")
                .font(.system(size: 17))
                .foregroundStyle(git ? Theme.success : Theme.iconTertiary)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 3) {
                Text("git").typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                if !git {
                    Text("git isn't installed: channels can't use a repo here.")
                        .typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Theme.groupPadH)
        .padding(.vertical, Theme.space12)
    }
}

// MARK: - Edit

/// The connection and the folders; Save sends only what changed.
struct MachineEditForm: View {
    let model: MachinesModel
    let machine: Machine
    @Environment(\.dismiss) private var dismiss
    @State private var host = ""
    @State private var port = ""
    @State private var user = ""
    @State private var key = MachineKeyChoice()
    @State private var roots: [String] = []
    @State private var saving = false
    @State private var error: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                MachineSectionLabel(text: "Connection", top: Theme.space16)
                MachineCard {
                    MachineField(label: "Host", text: $host, prompt: "192.168.50.20", id: "editHost")
                    MachineSeparator()
                    MachineField(label: "Port", text: $port, prompt: "22", id: "editPort", numeric: true)
                    MachineSeparator()
                    MachineField(label: "User", text: $user, prompt: "luiz", id: "editUser")
                }
                MachineSectionLabel(text: "Key")
                MachineKeyCard(choice: $key)
                MachineSectionLabel(text: "Folders")
                MachineRootsEditor(roots: $roots, mac: machine.os == "darwin")
                if let error {
                    Text(error).typeStyle(Typography.footnote).foregroundStyle(Theme.destructive)
                        .padding(.horizontal, Theme.marginScreen + Theme.groupPadH).padding(.top, Theme.space12)
                }
                Color.clear.frame(height: 30)
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Theme.bg.ignoresSafeArea())
        .navigationTitle("Edit \(machine.name)")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button { Task { await save() } } label: {
                    if saving { ProgressView() } else { Text("Save") }
                }
                .disabled(saving || body2 == nil)
                .accessibilityIdentifier("editSave")
            }
        }
        .onAppear {
            host = machine.host
            port = String(machine.port)
            user = machine.user
            key = MachineKeyChoice(path: machine.key, isDefault: machine.usesDefaultKey)
            roots = machine.roots.isEmpty ? [""] : machine.roots
        }
    }

    /// The edit, or nil when nothing valid changed.
    private var body2: MachineEditBody? {
        var b = MachineEditBody()
        let h = host.trimmingCharacters(in: .whitespaces), u = user.trimmingCharacters(in: .whitespaces)
        guard !h.isEmpty, !u.isEmpty, let p = Int(port), (1...65535).contains(p) else { return nil }
        if h != machine.host { b.host = h }
        if p != machine.port { b.port = p }
        if u != machine.user { b.user = u }
        let k = key.sent
        if (k.isEmpty && !machine.usesDefaultKey) || (!k.isEmpty && k != machine.key) { b.key = k }
        let r = MachineRules.cleanRoots(roots)
        if r != machine.roots { b.roots = r }
        if roots.contains(where: { MachineRules.rootProblem($0)?.hasPrefix("A folder") == true }) {
            return nil
        }
        return b.host == nil && b.port == nil && b.user == nil && b.key == nil && b.roots == nil ? nil : b
    }

    private func save() async {
        guard let b = body2 else { return }
        saving = true
        defer { saving = false }
        do {
            _ = try await model.edit(machine.name, b)
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

// MARK: - Form pieces (edit and add)

/// A labelled one-line field in a card row.
struct MachineField: View {
    let label: String
    @Binding var text: String
    let prompt: String
    let id: String
    var numeric = false

    var body: some View {
        HStack(spacing: Theme.space12) {
            Text(label).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary).frame(width: 52, alignment: .leading)
            TextField("", text: $text, prompt: Text(prompt).foregroundStyle(Theme.textPlaceholder))
                .typeStyle(Typography.body)
                .foregroundStyle(Theme.textPrimary)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .keyboardType(numeric ? .numberPad : .URL)
                .accessibilityIdentifier(id)
        }
        .padding(.horizontal, Theme.groupPadH)
        .frame(minHeight: 54)
    }
}

/// The key: the server user's default one, or a custom path on the server (§3).
struct MachineKeyChoice: Equatable {
    var custom = false
    var path = ""

    init() {}
    init(path: String, isDefault: Bool) {
        custom = !isDefault
        self.path = isDefault ? "" : path
    }

    /// What the API gets: "" for the default key.
    var sent: String { custom ? path.trimmingCharacters(in: .whitespaces) : "" }
    var valid: Bool { !custom || !sent.isEmpty }
}

struct MachineKeyCard: View {
    @Binding var choice: MachineKeyChoice

    var body: some View {
        MachineCard {
            HStack(spacing: Theme.space12) {
                Text("Key").typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                Spacer()
                Menu {
                    Picker("Key", selection: $choice.custom) {
                        Text("Default key").tag(false)
                        Text("Custom key").tag(true)
                    }
                } label: {
                    HStack(spacing: 6) {
                        Text(choice.custom ? "Custom key" : "Default key").typeStyle(Typography.body).foregroundStyle(Theme.textSecondary)
                        Image(systemName: "chevron.up.chevron.down").font(.system(size: 12, weight: .semibold)).foregroundStyle(Theme.iconTertiary)
                    }
                    .frame(minHeight: 54).contentShape(Rectangle())
                }
                .accessibilityIdentifier("machineKeyMenu")
            }
            .padding(.horizontal, Theme.groupPadH)
            if choice.custom {
                MachineSeparator()
                TextField("", text: $choice.path, prompt: Text("~/.ssh/lab_ed25519").foregroundStyle(Theme.textPlaceholder))
                    .typeStyle(Typography.body)
                    .foregroundStyle(Theme.textPrimary)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(.horizontal, Theme.groupPadH)
                    .frame(minHeight: 54)
                    .accessibilityIdentifier("machineKeyPath")
            }
        }
        Text(choice.custom
             ? "A private key file on the server. It stays there: only its path is saved. A key with a passphrase or one that needs a touch can't be used."
             : "The key a plain ssh would use for the server's user (~/.ssh/id_ed25519, then id_ecdsa, then id_rsa).")
            .typeStyle(Typography.footnote)
            .foregroundStyle(Theme.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
            .padding(.top, Theme.space8)
    }
}

/// The folder roots: one field each, + Add a folder (§2.2 step 6).
struct MachineRootsEditor: View {
    @Binding var roots: [String]
    var mac = false

    var body: some View {
        MachineCard {
            ForEach(roots.indices, id: \.self) { i in
                if i > 0 { MachineSeparator() }
                HStack(spacing: Theme.space12) {
                    Image(systemName: "folder").font(.system(size: 16)).foregroundStyle(Theme.iconSecondary)
                    TextField("", text: Binding(get: { i < roots.count ? roots[i] : "" },
                                                set: { if i < roots.count { roots[i] = $0 } }),
                              prompt: Text("~/work").foregroundStyle(Theme.textPlaceholder))
                        .typeStyle(Typography.body)
                        .foregroundStyle(Theme.textPrimary)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("root-\(i)")
                    if roots.count > 1 {
                        Button { _ = withAnimation(Motion.list.animation) { roots.remove(at: i) } } label: {
                            Image(systemName: "minus.circle").font(.system(size: 17)).foregroundStyle(Theme.iconTertiary)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Remove this folder")
                    }
                }
                .padding(.horizontal, Theme.groupPadH)
                .frame(minHeight: 54)
            }
            MachineSeparator()
            Button { withAnimation(Motion.list.animation) { roots.append("") } } label: {
                Label("Add a folder", systemImage: "plus")
                    .typeStyle(Typography.body).foregroundStyle(Theme.link)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Theme.groupPadH).frame(minHeight: 54).contentShape(Rectangle())
            }
            .buttonStyle(RowDim())
            .accessibilityIdentifier("rootAdd")
        }
        let problems = roots.compactMap { MachineRules.rootProblem($0) }
        Text(([problems.first].compactMap { $0 } + [
            "Sessions may use folders strictly inside one of these, never the folder itself or anything hidden.",
            mac ? "Use folders outside Documents, Desktop and Downloads: macOS asks there, and nobody can answer over SSH." : nil,
        ].compactMap { $0 }).joined(separator: " "))
            .typeStyle(Typography.footnote)
            // A bad path is an error; a root holding the home folder is W4: a warning, not a stop.
            .foregroundStyle(problems.contains { $0.hasPrefix("A folder") } ? Theme.destructive : Theme.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, Theme.marginScreen + Theme.groupPadH)
            .padding(.top, Theme.space8)
            .accessibilityIdentifier("rootsCaption")
    }
}
