import Foundation
import SwiftUI

// MARK: - What the server says (GET /update)

/// The server's self-update status (`GET /update`, `POST /update/check`,
/// `POST /update/apply`). Every field is optional on the wire: a missing or
/// mistyped one takes its default, so an older or newer server still decodes.
struct ServerUpdateStatus: Decodable, Equatable, Sendable {
    struct Build: Decodable, Equatable, Sendable {
        var version = ""
        var build = 0
        var commit = ""

        init(version: String = "", build: Int = 0, commit: String = "") {
            self.version = version
            self.build = build
            self.commit = commit
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: LenientKey.self)
            version = c.lenient("version") ?? ""
            build = c.lenient("build") ?? 0
            commit = c.lenient("commit") ?? ""
        }
    }

    struct Release: Decodable, Equatable, Sendable {
        var version = ""
        var build = 0
        var commit = ""
        var published: String?
        var notes = ""
        var min_app_build = 0
        var api = 0
        var schema = 0

        init(version: String = "", build: Int = 0, min_app_build: Int = 0) {
            self.version = version
            self.build = build
            self.min_app_build = min_app_build
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: LenientKey.self)
            version = c.lenient("version") ?? ""
            build = c.lenient("build") ?? 0
            commit = c.lenient("commit") ?? ""
            published = c.lenient("published")
            notes = c.lenient("notes") ?? ""
            min_app_build = c.lenient("min_app_build") ?? 0
            api = c.lenient("api") ?? 0
            schema = c.lenient("schema") ?? 0
        }
    }

    struct Apply: Decodable, Equatable, Sendable {
        var state = ""
        var detail = ""
        var from = ""
        var to = ""
        var from_build = 0
        var to_build = 0
        var at: String?

        init(state: String, detail: String = "", from: String = "", to: String = "") {
            self.state = state
            self.detail = detail
            self.from = from
            self.to = to
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: LenientKey.self)
            state = c.lenient("state") ?? ""
            detail = c.lenient("detail") ?? ""
            from = c.lenient("from") ?? ""
            to = c.lenient("to") ?? ""
            from_build = c.lenient("from_build") ?? 0
            to_build = c.lenient("to_build") ?? 0
            at = c.lenient("at")
        }
    }

    /// A session at work while an update is on offer (the owner's status).
    struct BusySession: Decodable, Equatable, Sendable {
        var id = ""
        var name = ""
        var agent = ""
        var status = ""

        init(id: String, name: String = "", agent: String = "", status: String = "") {
            self.id = id
            self.name = name
            self.agent = agent
            self.status = status
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: LenientKey.self)
            id = c.lenient("id") ?? ""
            name = c.lenient("name") ?? ""
            agent = c.lenient("agent") ?? ""
            status = c.lenient("status") ?? ""
        }
    }

    var policy = ""
    var channel = ""
    var current = Build()
    /// The running server's minimum app build (CFBundleVersion); 0: any.
    var min_app_build = 0
    var checking = false
    var last_check: String?
    var last_error = ""
    /// The channel has no release yet (not an error).
    var no_release = false
    var available: Release?
    /// Why the available update can't be applied.
    var blocked = ""
    var warnings: [String] = []
    /// A verified copy is ready.
    var staged = ""
    /// Present only when an apply is possible: sent back to apply.
    var confirm = ""
    var apply: Apply?
    /// Sessions at work: applying restarts the server under them, so the
    /// card asks "Restart anyway" first (TN-493).
    var busy_sessions: [BusySession] = []

    init(current: Build = Build()) {
        self.current = current
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: LenientKey.self)
        policy = c.lenient("policy") ?? ""
        channel = c.lenient("channel") ?? ""
        current = c.lenient("current") ?? Build()
        min_app_build = c.lenient("min_app_build") ?? 0
        checking = c.lenient("checking") ?? false
        last_check = c.lenient("last_check")
        last_error = c.lenient("last_error") ?? ""
        no_release = c.lenient("no_release") ?? false
        available = c.lenient("available")
        blocked = c.lenient("blocked") ?? ""
        warnings = c.lenient("warnings") ?? []
        staged = c.lenient("staged") ?? ""
        confirm = c.lenient("confirm") ?? ""
        apply = c.lenient("apply")
        busy_sessions = c.lenient("busy_sessions") ?? []
    }
}

/// Any JSON key, so a status decodes field by field.
struct LenientKey: CodingKey {
    let stringValue: String
    var intValue: Int? { nil }
    init(stringValue: String) { self.stringValue = stringValue }
    init?(intValue: Int) { nil }
}

extension KeyedDecodingContainer where Key == LenientKey {
    /// The field, or nil when it is missing, null or of another type.
    func lenient<T: Decodable>(_ key: String) -> T? {
        (try? decodeIfPresent(T.self, forKey: LenientKey(stringValue: key))) ?? nil
    }
}

extension API {
    func updateStatus() async throws -> ServerUpdateStatus {
        try await call("GET", "/update")
    }

    /// Downloads and verifies a new release when there is one: can take a minute.
    func updateCheck() async throws -> ServerUpdateStatus {
        try await call("POST", "/update/check", body: [String: String](), timeout: 120)
    }

    /// 202: the server starts the update (selftest, backup, swap, restart).
    /// 409 while sessions are at work, unless `restartAnyway`.
    func updateApply(confirm: String, appBuild: Int, restartAnyway: Bool) async throws -> ServerUpdateStatus {
        try await call("POST", "/update/apply",
                       body: UpdateApplyBody(confirm: confirm, app_build: appBuild, restart_anyway: restartAnyway), timeout: 30)
    }
}

struct UpdateApplyBody: Encodable, Sendable {
    let confirm: String
    let app_build: Int
    let restart_anyway: Bool
}

// MARK: - What the card shows

/// Where an apply is: running, or how it ended.
enum UpdatePhase: Equatable {
    case running
    case done
    case rolledBack
    case failed

    init?(_ apply: ServerUpdateStatus.Apply?) {
        guard let state = apply?.state, !state.isEmpty else { return nil }
        switch state {
        case "done": self = .done
        case "rolled_back": self = .rolledBack
        case "failed": self = .failed
        default: self = .running // selftest, backup, swapping, restarting (and any newer step)
        }
    }

    var isRunning: Bool { self == .running }
}

/// Everything the server-update card shows, worked out from a status and
/// this app's build. Pure, so the tests read it without a view.
struct UpdateCardContent: Equatable {
    /// "Server 0.1.0 (build 155)".
    var server: String
    /// "Last checked 5 min ago", "No release yet", "Check failed: ...".
    var checkLine: String?
    var checkFailed = false
    /// The running server needs a newer app (top-level min_app_build).
    var appTooOld: String?
    /// "Update available: 0.2.0 (build 170)".
    var available: String?
    /// Why the update can't be applied.
    var blocked: String?
    var warnings: [String] = []
    /// The release needs a newer app than this one.
    var releaseNeedsApp: String?
    /// The Update button shows (an apply is possible and allowed).
    var canUpdate = false
    /// The version the Update button installs.
    var updateVersion = ""
    /// While an apply runs: what it is doing.
    var progress: String?
    /// How the last apply ended.
    var result: String?
    var resultPhase: UpdatePhase?
    /// Sessions at work, said before the update restarts the server.
    var busy: String?

    static func busyMessage(_ sessions: [ServerUpdateStatus.BusySession]) -> String? {
        guard !sessions.isEmpty else { return nil }
        let names = sessions.map { s in
            let name = s.name.isEmpty ? s.id : s.name
            let what = [s.agent, s.status].filter { !$0.isEmpty }.joined(separator: ", ")
            return what.isEmpty ? name : "\(name) (\(what))"
        }
        let count = sessions.count == 1 ? "1 session is" : "\(sessions.count) sessions are"
        return "\(count) at work: \(names.joined(separator: ", ")). The server restarts: they keep running, but nothing reaches them for up to a minute."
    }

    static func confirmMessage(_ version: String) -> String {
        "Update the server to \(version)? It restarts; sessions keep running. If the new version is not healthy within a minute it rolls back."
    }

    static let timedOut = "The server hasn't come back after 3 minutes. Check it from your Mac."

    static func progressText(_ apply: ServerUpdateStatus.Apply) -> String {
        let detail = apply.detail.trimmingCharacters(in: .whitespacesAndNewlines)
        if !detail.isEmpty { return detail }
        switch apply.state {
        case "selftest": return "Testing the new version…"
        case "backup": return "Backing up…"
        case "swapping": return "Installing…"
        case "restarting": return "Restarting…"
        default: return "Updating…"
        }
    }

    /// `appBuild`: this app's CFBundleVersion (nil: unknown, nothing is held back for it).
    init(_ s: ServerUpdateStatus, appBuild: Int?, now: Date = Date(), timedOut: Bool = false) {
        let version = s.current.version.isEmpty ? "?" : s.current.version
        server = s.current.build > 0 ? "Server \(version) (build \(s.current.build))" : "Server \(version)"

        if s.checking {
            checkLine = "Checking for updates…"
        } else if !s.last_error.isEmpty {
            checkLine = "Check failed: \(s.last_error)"
            checkFailed = true
        } else if s.no_release {
            checkLine = "No release yet"
        } else if let at = ServerTime.parse(s.last_check) {
            checkLine = "Last checked \(Ago.text(at, now: now))"
        }

        if let appBuild, s.min_app_build > appBuild {
            appTooOld = "Update the app: the server needs app build \(s.min_app_build) or newer (this is build \(appBuild))"
        }

        let phase = UpdatePhase(s.apply)
        if let apply = s.apply, let phase {
            switch phase {
            case .running:
                progress = timedOut ? nil : UpdateCardContent.progressText(apply)
                if timedOut {
                    result = UpdateCardContent.timedOut
                    resultPhase = .failed
                }
            case .done:
                result = "Updated to \(apply.to.isEmpty ? version : apply.to)"
            case .rolledBack:
                result = "Rolled back to \(apply.from.isEmpty ? version : apply.from)"
                    + (apply.detail.isEmpty ? "" : ": \(apply.detail)")
            case .failed:
                result = "Update failed" + (apply.detail.isEmpty ? "" : ": \(apply.detail)")
            }
            if phase != .running { resultPhase = phase }
        }

        if let a = s.available, !a.version.isEmpty || a.build > 0 {
            available = "Update available: \(a.version)" + (a.build > 0 ? " (build \(a.build))" : "")
            updateVersion = a.version
            if !s.blocked.isEmpty { blocked = s.blocked }
            warnings = s.warnings.filter { !$0.isEmpty }
            if let appBuild, a.min_app_build > appBuild {
                releaseNeedsApp = "Update the app first (needs build \(a.min_app_build))"
            }
            canUpdate = !s.confirm.isEmpty && blocked == nil && releaseNeedsApp == nil && phase?.isRunning != true
            busy = UpdateCardContent.busyMessage(s.busy_sessions)
        }
    }
}

/// This app's build (CFBundleVersion), as the server compares it.
enum AppBuild {
    static var current: Int? {
        (Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String).flatMap { Int($0) }
    }
}

// MARK: - The card's state

/// Loads the status, checks, applies, and follows an apply through the
/// server's restart. The network is injected, so the tests drive it.
@MainActor @Observable
final class UpdateCardModel {
    typealias Fetch = @Sendable () async throws -> ServerUpdateStatus
    typealias ApplyCall = @Sendable (_ confirm: String, _ appBuild: Int, _ restartAnyway: Bool) async throws -> ServerUpdateStatus

    /// nil: the card is hidden (not loaded yet, or the server has no `/update`).
    private(set) var status: ServerUpdateStatus?
    private(set) var checking = false
    private(set) var applying = false
    private(set) var timedOut = false
    /// Why the last button press failed.
    private(set) var actionError: String?
    /// The server refused the apply because sessions are at work: the card
    /// asks "Restart anyway".
    var askRestartAnyway = false

    let appBuild: Int?
    private let fetch: Fetch
    private let check: Fetch
    private let applyCall: ApplyCall
    private let pause: @Sendable (Duration) async -> Void
    private let clock: @Sendable () -> Date

    static let pollEvery: Duration = .seconds(2)
    static let pollLimit: TimeInterval = 180

    init(appBuild: Int?, fetch: @escaping Fetch, check: @escaping Fetch, apply: @escaping ApplyCall,
         pause: @escaping @Sendable (Duration) async -> Void = { try? await Task.sleep(for: $0) },
         clock: @escaping @Sendable () -> Date = { Date() }) {
        self.appBuild = appBuild
        self.fetch = fetch
        self.check = check
        self.applyCall = apply
        self.pause = pause
        self.clock = clock
    }

    convenience init(api: API) {
        self.init(appBuild: AppBuild.current,
                  fetch: { try await api.updateStatus() },
                  check: { try await api.updateCheck() },
                  apply: { try await api.updateApply(confirm: $0, appBuild: $1, restartAnyway: $2) })
    }

    var content: UpdateCardContent? {
        status.map { UpdateCardContent($0, appBuild: appBuild, now: clock(), timedOut: timedOut) }
    }

    /// The first load: any failure (404, a body that isn't a status) hides
    /// the card. An apply already running (the page opened mid-update) is followed.
    func load() async {
        do {
            status = try await fetch()
        } catch {
            if !applying { status = nil }
            return
        }
        if UpdatePhase(status?.apply)?.isRunning == true, !applying {
            await follow()
        }
    }

    func checkNow() async {
        guard !checking else { return }
        checking = true
        actionError = nil
        defer { checking = false }
        do {
            status = try await check()
        } catch {
            actionError = error.localizedDescription
            if let s = try? await fetch() { status = s }
        }
    }

    /// `restartAnyway`: the owner saw the sessions at work and goes on.
    func applyUpdate(restartAnyway: Bool = false) async {
        guard let s = status, !applying, !s.confirm.isEmpty else { return }
        actionError = nil
        askRestartAnyway = false
        timedOut = false
        do {
            status = try await applyCall(s.confirm, appBuild ?? 0, restartAnyway)
        } catch {
            if let s = try? await fetch() { status = s }
            // 409 with sessions at work: ask, rather than show an error.
            if !restartAnyway, (error as? APIError)?.status == 409, status?.busy_sessions.isEmpty == false {
                askRestartAnyway = true
            } else {
                actionError = error.localizedDescription
            }
            return
        }
        await follow()
    }

    /// Polls every 2 s, through the restart's connection errors, until the
    /// apply ends or 3 minutes pass.
    func follow() async {
        applying = true
        defer { applying = false }
        let start = clock()
        while UpdatePhase(status?.apply)?.isRunning ?? true {
            if clock().timeIntervalSince(start) >= Self.pollLimit {
                timedOut = true
                return
            }
            await pause(Self.pollEvery)
            if Task.isCancelled { return }
            if let s = try? await fetch() {
                status = s
                // A server without a record of the apply answered: nothing to follow.
                if s.apply == nil { return }
            }
        }
    }
}

// MARK: - The view

/// The access page's "Server" card: the version, updates, and the apply.
struct UpdateCard: View {
    let api: API
    @State private var model: UpdateCardModel
    @State private var confirming = false

    init(api: API) {
        self.api = api
        _model = State(initialValue: UpdateCardModel(api: api))
    }

    var body: some View {
        // Keep the task on a layout view that exists before the status loads.
        VStack(alignment: .leading, spacing: 0) {
            if let c = model.content {
                VStack(alignment: .leading, spacing: 0) {
                    Text("Server")
                        .typeStyle(Typography.sectionLabel)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.leading, Theme.marginScreen + Theme.groupPadH)
                        .padding(.top, 33)
                    card(c)
                        .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.cardGrouped))
                        .padding(.horizontal, Theme.marginScreen)
                        .padding(.top, 12)
                }
                .confirmationDialog("Update the server?", isPresented: $confirming, titleVisibility: .visible) {
                    if c.busy != nil {
                        Button("Restart anyway") { Task { await model.applyUpdate(restartAnyway: true) } }
                    } else {
                        Button("Update to \(c.updateVersion)") { Task { await model.applyUpdate() } }
                    }
                    Button("Cancel", role: .cancel) {}
                } message: {
                    Text([c.busy, UpdateCardContent.confirmMessage(c.updateVersion)].compactMap { $0 }.joined(separator: "\n\n"))
                }
                .confirmationDialog("Sessions are at work", isPresented: $model.askRestartAnyway, titleVisibility: .visible) {
                    Button("Restart anyway") { Task { await model.applyUpdate(restartAnyway: true) } }
                    Button("Cancel", role: .cancel) {}
                } message: {
                    Text(c.busy ?? "Sessions are at work. The server restarts: they keep running.")
                }
            }
        }
        .task { await model.load() }
    }

    private func card(_ c: UpdateCardContent) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if let tooOld = c.appTooOld {
                Label(tooOld, systemImage: "exclamationmark.triangle.fill")
                    .typeStyle(Typography.bodyEmphasis)
                    .foregroundStyle(Theme.warningSalmon)
                    .accessibilityIdentifier("update-app-too-old")
            }
            HStack(alignment: .top, spacing: 0) {
                Image(systemName: "arrow.triangle.2.circlepath")
                    .font(.system(size: Theme.glyphRow + 2))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 24)
                VStack(alignment: .leading, spacing: 3) {
                    Text(c.server).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                        .accessibilityIdentifier("update-server")
                    if let line = c.checkLine {
                        Text(line)
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(c.checkFailed ? Theme.warningSalmon : Theme.textSecondary)
                            .lineLimit(3)
                    }
                }
                .padding(.leading, 12)
                Spacer(minLength: 8)
                checkButton
            }
            if let available = c.available {
                VStack(alignment: .leading, spacing: 4) {
                    Text(available).typeStyle(Typography.bodyStrong).foregroundStyle(Theme.textPrimary)
                        .accessibilityIdentifier("update-available")
                    if let blocked = c.blocked {
                        Text(blocked).typeStyle(Typography.subhead).foregroundStyle(Theme.warningSalmon)
                    }
                    if let needs = c.releaseNeedsApp {
                        Text(needs).typeStyle(Typography.subhead).foregroundStyle(Theme.warningSalmon)
                    }
                    if let busy = c.busy {
                        Label(busy, systemImage: "exclamationmark.triangle")
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(Theme.textSecondary)
                            .accessibilityIdentifier("update-busy")
                    }
                    ForEach(c.warnings, id: \.self) { w in
                        Label(w, systemImage: "exclamationmark.circle")
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(Theme.textSecondary)
                    }
                }
                .padding(.leading, 36)
            }
            if let progress = c.progress {
                HStack(spacing: 10) {
                    ProgressView().tint(Theme.textSecondary)
                    Text(progress).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
                }
                .padding(.leading, 36)
                .accessibilityIdentifier("update-progress")
            }
            if let result = c.result {
                Text(result)
                    .typeStyle(Typography.subhead)
                    .foregroundStyle(c.resultPhase == .done ? Theme.success : Theme.warningSalmon)
                    .padding(.leading, 36)
                    .accessibilityIdentifier("update-result")
            }
            if let error = model.actionError {
                Text(error)
                    .typeStyle(Typography.subhead)
                    .foregroundStyle(Theme.warningSalmon)
                    .padding(.leading, 36)
            }
            if c.canUpdate {
                Button { confirming = true } label: {
                    Text("Update")
                        .typeStyle(Typography.bodyStrong)
                        .foregroundStyle(Theme.textPrimary)
                        .padding(.horizontal, 18)
                        .frame(height: 30.3)
                        .background(Capsule().fill(Theme.cardGrouped))
                        .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
                }
                .buttonStyle(Pressable())
                .disabled(model.applying)
                .padding(.leading, 36)
                .accessibilityIdentifier("update-apply")
            }
        }
        .padding(.horizontal, Theme.groupPadH)
        .padding(.vertical, 16)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var checkButton: some View {
        Button { Task { await model.checkNow() } } label: {
            Group {
                if model.checking || model.status?.checking == true {
                    ProgressView().tint(Theme.textSecondary)
                } else {
                    Text("Check now").typeStyle(Typography.subhead).foregroundStyle(Theme.textPrimary)
                }
            }
            .padding(.horizontal, 12)
            .frame(height: 30.3)
            .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
        }
        .buttonStyle(Pressable())
        .disabled(model.checking || model.applying)
        .accessibilityIdentifier("update-check")
    }
}
