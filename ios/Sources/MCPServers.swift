import AuthenticationServices
import SwiftUI

enum MCPAuthentication: String, Codable, CaseIterable, Identifiable, Sendable {
    case bearer, oauth

    var id: Self { self }
    var title: String { self == .bearer ? "Bearer token" : "OAuth" }
}

enum MCPApprovalMode: String, Codable, CaseIterable, Sendable {
    case ask = "ask_always"
    case read = "allow_read_only"
    case all = "allow_read_write"

    var title: String {
        switch self {
        case .ask: "Ask every time"
        case .read: "Allow read-only"
        case .all: "Allow read and write"
        }
    }
}

struct MCPServer: Decodable, Identifiable, Sendable {
    let id: String
    let name: String
    let url: String
    let auth: MCPAuthentication
    let enabled: Bool
    let main: Bool
    private let authorizationPresent: Bool?
    private let privateHost: Bool?
    private let channels: [String]?
    private let auto_tools: [String]?
    private let approval_mode: MCPApprovalMode?
    private let approval_revision: String?

    private enum CodingKeys: String, CodingKey {
        case id, name, url, auth, enabled, main, channels, auto_tools, approval_mode, approval_revision
        case authorizationPresent = "authenticated"
        case privateHost = "private"
    }

    var authenticated: Bool { authorizationPresent ?? false }
    var allowsPrivateHost: Bool { privateHost ?? false }
    var channelIDs: [String] { channels ?? [] }
    var selectedTools: Bool { approval_mode == nil && !(auto_tools ?? []).isEmpty }
    var policy: MCPApprovalMode? { selectedTools ? nil : approval_mode ?? .ask }
    var hasAutomaticTools: Bool { policy != .ask }
    var canReviewTools: Bool { selectedTools || policy == .ask }

    func policyUpdate(_ mode: MCPApprovalMode) -> MCPServerUpdate {
        MCPServerUpdate(approval_mode: mode, approval_revision: mode == .ask ? nil : approval_revision)
    }

    var policyDetail: String {
        switch policy {
        case .all: "All tools on this server can run automatically, including new tools and tools that change data."
        case .read: "Tools the provider marks as read-only can run automatically. Other calls require approval."
        case .ask: "Every call requires approval. Test the connection to allow individual read-only tools."
        case nil: "Only the read-only tools you reviewed run automatically. Changing the policy clears your selections."
        }
    }

    var status: String {
        if !enabled { return "Disabled" }
        if !authenticated { return auth == .oauth ? "Authorization needed" : "Token needed" }
        return "Enabled"
    }
}

struct MCPTool: Decodable, Identifiable, Sendable {
    let name: String
    let description: String?
    let read_only: Bool?
    let review_token: String?
    let auto_approved: Bool?

    var id: String { name }
    var canApproveAutomatically: Bool { read_only == true && review_token?.isEmpty == false }
}

struct MCPToolApproval: Encodable, Sendable {
    let name: String
    var review_token: String? = nil
}

struct MCPWorkerCapabilities: Decodable, Sendable {
    var ssh_workers: Bool? = nil

    func compatibilityLabel(for channel: Channel) -> String? {
        guard let machine = channel.machine, !machine.isEmpty else { return nil }
        return ssh_workers == true ? "SSH worker" : "SSH worker requires server configuration"
    }
}

/// Fields omitted from a PATCH keep their saved values.
struct MCPServerUpdate: Encodable, Sendable {
    var name: String?
    var url: String?
    var auth: MCPAuthentication?
    var enabled: Bool?
    var main: Bool?
    var channels: [String]?
    var auto_tools: [String]?
    var tool_approval: MCPToolApproval?
    var approval_mode: MCPApprovalMode?
    var approval_revision: String?
    var token: String?
    var client_id: String?
    var client_secret: String?
    var client_issuer: String?
    var `private`: Bool?
    var private_ca_pem: String?

    static func isHTTPSAddress(_ value: String) -> Bool {
        guard let endpoint = URLComponents(string: value),
              endpoint.scheme?.lowercased() == "https", let host = endpoint.host, !host.isEmpty else { return false }
        return endpoint.user == nil && endpoint.password == nil && endpoint.query == nil && endpoint.fragment == nil
    }

    static func validOAuthCredentials(clientID: String?, clientSecret: String?, issuer: String?) -> Bool {
        if let issuer, !isHTTPSAddress(issuer) { return false }
        return clientSecret == nil || (clientID != nil && issuer != nil)
    }
}

private struct MCPOAuthStart: Decodable {
    let authorization_url: URL
    let phone_loopback: Bool?
}

private extension API {
    func mcpServers() async throws -> [MCPServer] {
        let servers: [MCPServer]? = try await call("GET", "/mcp/connections")
        return servers ?? []
    }

    func mcpCapabilities() async throws -> MCPWorkerCapabilities {
        try await call("GET", "/mcp/capabilities")
    }

    func saveMCPServer(_ update: MCPServerUpdate, id: String? = nil) async throws -> MCPServer {
        if let id {
            return try await call("PATCH", mcpPath(id), body: update, timeout: 30)
        }
        return try await call("POST", "/mcp/connections", body: update, timeout: 30)
    }

    func removeMCPServer(_ id: String) async throws {
        let _: [String: Bool] = try await call("DELETE", mcpPath(id))
    }

    func mcpTools(_ id: String) async throws -> [MCPTool] {
        let tools: [MCPTool]? = try await call("GET", mcpPath(id) + "/tools", timeout: 30)
        return tools ?? []
    }

    func startMCPAuthorization(_ id: String) async throws -> MCPOAuthStart {
        try await call("POST", mcpPath(id) + "/oauth/begin", body: ["phone_loopback": true], timeout: 30)
    }

    func finishMCPAuthorization(_ id: String, reply: MCPOAuthReply) async throws -> MCPServer {
        try await call("POST", mcpPath(id) + "/oauth/finish", body: reply, timeout: 30)
    }

    private func mcpPath(_ id: String) -> String {
        let segment = id.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? ""
        return "/mcp/connections/\(segment)"
    }
}

struct MCPServersPage: View {
    let api: API
    @Environment(\.dismiss) private var dismiss
    @State private var channels: [Channel]
    @State private var capabilities = MCPWorkerCapabilities()
    @State private var servers: [MCPServer]?
    @State private var failure: String?
    @State private var adding = false
    @State private var path: [String] = []

    init(api: API, channels: [Channel]) {
        self.api = api
        _channels = State(initialValue: channels)
    }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if let servers {
                    if servers.isEmpty {
                        ContentUnavailableView("No MCP servers", systemImage: "point.3.connected.trianglepath.dotted",
                                               description: Text("Add a server to give Switchboard access to its tools."))
                    } else {
                        ForEach(servers) { server in
                            NavigationLink(value: server.id) {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(server.name)
                                    Text(server.status)
                                        .font(.subheadline)
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                } else if failure == nil {
                    ProgressView("Loading servers…")
                }
                if let failure {
                    Section {
                        Text(failure)
                        Button("Try again") { Task { await load() } }
                    }
                }
            }
            .refreshable { await load() }
            .navigationTitle("MCP servers")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Back", systemImage: "chevron.left") { dismiss() }
                        .labelStyle(.iconOnly)
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("Add server", systemImage: "plus") { adding = true }
                        .labelStyle(.iconOnly)
                        .disabled(servers == nil)
                }
            }
            .navigationDestination(for: String.self) { id in
                if let server = servers?.first(where: { $0.id == id }) {
                    MCPServerDetail(api: api, server: server, channels: channels, capabilities: capabilities, onSave: save) {
                        path = []
                        servers?.removeAll { $0.id == id }
                    }
                }
            }
        }
        .tint(Theme.textPrimary)
        .preferredColorScheme(.dark)
        .task { await load() }
        .sheet(isPresented: $adding) {
            MCPServerEditor(api: api, server: nil, channels: channels, capabilities: capabilities) { server in
                save(server)
                path = [server.id]
            }
        }
    }

    private func save(_ server: MCPServer) {
        var list = servers ?? []
        if let index = list.firstIndex(where: { $0.id == server.id }) {
            list[index] = server
        } else {
            list.append(server)
        }
        servers = list.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    private func load() async {
        async let availableChannels = try? api.channels()
        async let availableCapabilities = try? api.mcpCapabilities()
        do {
            let list = try await api.mcpServers()
            guard !Task.isCancelled else { return }
            servers = list.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
            failure = nil
        } catch where !Task.isCancelled {
            failure = error.localizedDescription
        } catch {}
        let (list, workers) = await (availableChannels, availableCapabilities)
        guard !Task.isCancelled else { return }
        if let list { channels = list }
        capabilities = workers ?? MCPWorkerCapabilities()
    }
}

private struct MCPServerDetail: View {
    let api: API
    let channels: [Channel]
    let capabilities: MCPWorkerCapabilities
    let onSave: (MCPServer) -> Void
    let onRemove: () -> Void
    @State private var server: MCPServer
    @State private var tools: [MCPTool]?
    @State private var busy = false
    @State private var editing = false
    @State private var removing = false
    @State private var confirmingAll = false
    @State private var failure: String?
    @State private var browser = MCPOAuthBrowser()

    init(api: API, server: MCPServer, channels: [Channel], capabilities: MCPWorkerCapabilities,
         onSave: @escaping (MCPServer) -> Void,
         onRemove: @escaping () -> Void) {
        self.api = api
        self.channels = channels
        self.capabilities = capabilities
        self.onSave = onSave
        self.onRemove = onRemove
        _server = State(initialValue: server)
    }

    var body: some View {
        List {
            Section {
                LabeledContent("Status", value: server.status)
                LabeledContent("Authentication", value: server.auth.title)
                Text(verbatim: server.url)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                Toggle("Enabled", isOn: Binding(get: { server.enabled }, set: setEnabled))
                    .tint(Theme.success)
            }
            Section("Available to") {
                Toggle("Main chat and voice", isOn: Binding(get: { server.main }, set: setMainAccess))
                    .tint(Theme.success)
                ForEach(server.channelIDs, id: \.self) { id in
                    Text(channels.first(where: { $0.id == id })?.name ?? id)
                }
                if !server.main && server.channelIDs.isEmpty {
                    Text("No channels selected").foregroundStyle(.secondary)
                }
            }
            Section {
                if server.auth == .oauth {
                    Button(server.authenticated ? "Reconnect" : "Connect with OAuth", action: authorize)
                        .disabled(!server.enabled)
                }
                Button("Test connection", action: test)
                    .disabled(!server.enabled || !server.authenticated)
                if let tools {
                    Text("Connection succeeded. \(tools.count) tools found.")
                        .foregroundStyle(.secondary)
                }
                if busy { ProgressView() }
                if let failure { Text(failure).foregroundStyle(.red) }
            }
            Section {
                Picker("Approval policy", selection: Binding(get: { server.policy }, set: choosePolicy)) {
                    if server.selectedTools { Text("Selected tools").tag(nil as MCPApprovalMode?) }
                    ForEach(MCPApprovalMode.allCases, id: \.self) { policy in
                        Text(policy.title).tag(Optional(policy))
                    }
                }
                .disabled(!server.authenticated)
                if server.hasAutomaticTools {
                    Button("Require approval for all tools") { setPolicy(.ask) }
                }
            } header: {
                Text("Tool approvals")
            } footer: {
                Text(server.policyDetail)
            }
            .confirmationDialog("Allow all tools on \(server.name)?", isPresented: $confirmingAll, titleVisibility: .visible) {
                Button("Allow read and write") { setPolicy(.all) }
            } message: {
                Text("Current and future tools may change data without confirmation in every conversation with access to this server.")
            }
            if let tools {
                Section("Tools") {
                    ForEach(tools) { tool in
                        VStack(alignment: .leading, spacing: 6) {
                            Text(tool.name).font(.body.weight(.medium))
                            if let description = tool.description, !description.isEmpty {
                                Text(description).font(.footnote).foregroundStyle(.secondary)
                            }
                            Text(tool.read_only == true ? "Provider marks as read-only" : "May change data")
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                            if server.canReviewTools && tool.canApproveAutomatically {
                                Toggle("Run without asking", isOn: Binding(get: { tool.auto_approved == true },
                                                                            set: { setToolApproval(tool, enabled: $0) }))
                                    .tint(Theme.success)
                                    .accessibilityLabel("Run \(tool.name) without asking")
                            }
                        }
                    }
                }
            }
            Section {
                Button("Remove server", role: .destructive) { removing = true }
            }
        }
        .disabled(busy)
        .navigationTitle(server.name)
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(busy)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Edit") { editing = true }
                    .disabled(busy)
            }
        }
        .sheet(isPresented: $editing) {
            MCPServerEditor(api: api, server: server, channels: channels, capabilities: capabilities) { updated in
                update(updated)
                tools = nil
                failure = nil
            }
        }
        .confirmationDialog("Remove \(server.name)?", isPresented: $removing, titleVisibility: .visible) {
            Button("Remove server", role: .destructive, action: remove)
        } message: {
            Text("Switchboard will lose access to this server and its tools.")
        }
    }

    private func setToolApproval(_ tool: MCPTool, enabled: Bool) {
        let approval = MCPToolApproval(name: tool.name, review_token: enabled ? tool.review_token : nil)
        perform {
            update(try await api.saveMCPServer(MCPServerUpdate(tool_approval: approval), id: server.id))
            try await refreshTools()
        }
    }

    private func choosePolicy(_ mode: MCPApprovalMode?) {
        guard let mode, mode != server.policy else { return }
        if mode == .all { confirmingAll = true } else { setPolicy(mode) }
    }

    private func setPolicy(_ mode: MCPApprovalMode) {
        perform {
            update(try await api.saveMCPServer(server.policyUpdate(mode), id: server.id))
            if tools != nil { try await refreshTools() }
        }
    }

    private func setMainAccess(_ enabled: Bool) {
        perform {
            update(try await api.saveMCPServer(MCPServerUpdate(main: enabled), id: server.id))
            if tools != nil { try await refreshTools() }
        }
    }

    private func setEnabled(_ enabled: Bool) {
        perform {
            update(try await api.saveMCPServer(MCPServerUpdate(enabled: enabled), id: server.id))
            tools = nil
        }
    }

    private func test() {
        perform { try await refreshTools() }
    }

    private func refreshTools() async throws {
        tools = nil
        tools = try await api.mcpTools(server.id)
    }

    private func authorize() {
        perform {
            let start = try await api.startMCPAuthorization(server.id)
            let url = start.authorization_url
            guard url.scheme?.lowercased() == "https", let host = url.host, !host.isEmpty,
                  url.user == nil, url.password == nil else {
                throw APIError(message: "The server returned an invalid authorization address.")
            }
            let loopback: MCPOAuthLoopback?
            if start.phone_loopback == true {
                let parameters = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
                guard let state = parameters.first(where: { $0.name == "state" })?.value, !state.isEmpty,
                      parameters.first(where: { $0.name == "redirect_uri" })?.value == MCPOAuthLoopback.redirectURI else {
                    throw APIError(message: "The OAuth request is missing its iPhone callback.")
                }
                loopback = try await MCPOAuthLoopback.start(state: state)
            } else {
                loopback = nil
            }
            defer { loopback?.stop() }
            let callback = try await browser.authenticate(at: url)
            let reply = try MCPOAuthReply(callback: callback)
            update(try await api.finishMCPAuthorization(server.id, reply: reply))
            tools = nil
        }
    }

    private func remove() {
        perform {
            try await api.removeMCPServer(server.id)
            onRemove()
        }
    }

    private func update(_ updated: MCPServer) {
        server = updated
        onSave(updated)
    }

    private func perform(_ operation: @escaping @MainActor () async throws -> Void) {
        guard !busy else { return }
        busy = true
        failure = nil
        Task {
            defer { busy = false }
            do {
                try await operation()
            } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
                return
            } catch {
                failure = error.localizedDescription
            }
        }
    }
}

private struct MCPServerEditor: View {
    let api: API
    let server: MCPServer?
    let channels: [Channel]
    let capabilities: MCPWorkerCapabilities
    let onSave: (MCPServer) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name: String
    @State private var url: String
    @State private var auth: MCPAuthentication
    @State private var token = ""
    @State private var clientID = ""
    @State private var clientSecret = ""
    @State private var clientIssuer = ""
    @State private var privateCA = ""
    @State private var allowsPrivateHost: Bool
    @State private var removeCA = false
    @State private var shareMain: Bool
    @State private var channelIDs: Set<String>
    @State private var saving = false
    @State private var failure: String?

    init(api: API, server: MCPServer?, channels: [Channel], capabilities: MCPWorkerCapabilities,
         onSave: @escaping (MCPServer) -> Void) {
        self.api = api
        self.server = server
        self.channels = channels
        self.capabilities = capabilities
        self.onSave = onSave
        _name = State(initialValue: server?.name ?? "")
        _url = State(initialValue: server?.url ?? "")
        _auth = State(initialValue: server?.auth ?? .bearer)
        _allowsPrivateHost = State(initialValue: server?.allowsPrivateHost ?? false)
        _shareMain = State(initialValue: server?.main ?? false)
        _channelIDs = State(initialValue: Set(server?.channelIDs ?? []))
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Server") {
                    TextField("Name", text: $name)
                    TextField("HTTPS URL", text: $url)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    Picker("Authentication", selection: $auth) {
                        ForEach(MCPAuthentication.allCases) { method in
                            Text(method.title).tag(method)
                        }
                    }
                }
                Section {
                    if auth == .bearer {
                        SecureField(keepsBearer ? "New bearer token" : "Bearer token", text: $token)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    } else {
                        TextField("OAuth client ID (optional)", text: $clientID)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        SecureField("OAuth client secret (optional)", text: $clientSecret)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        TextField("Trusted OAuth issuer URL (optional)", text: $clientIssuer)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                } header: {
                    Text("Credentials")
                } footer: {
                    if auth == .oauth {
                        Text("A client secret requires its client ID and trusted issuer URL. Authorize after saving.")
                    }
                    if sameEndpoint {
                        Text("Leave blank to keep saved credentials.")
                    }
                }
                Section("Available to") {
                    Toggle("Main", isOn: $shareMain)
                    ForEach(channelChoices, id: \.id) { choice in
                        Toggle(isOn: channelSelection(for: choice.id)) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(choice.name)
                                if let label = choice.detail {
                                    Text(label).font(.footnote).foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                }
                Section {
                    Toggle("Allow private network address", isOn: $allowsPrivateHost)
                    TextField("PEM certificate (optional)", text: $privateCA, axis: .vertical)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .lineLimit(3...8)
                        .disabled(removeCA && sameEndpoint)
                    if sameEndpoint {
                        Toggle("Remove saved CA certificate", isOn: $removeCA)
                    }
                } header: {
                    Text("Network and trust")
                } footer: {
                    Text("A private CA certificate lets Switchboard verify this server’s HTTPS connection.")
                }
                if saving { ProgressView("Saving…") }
                if let failure { Text(failure).foregroundStyle(.red) }
            }
            .disabled(saving)
            .navigationTitle(server == nil ? "Add MCP server" : "Edit MCP server")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }.disabled(saving)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save).disabled(saving || !canSave)
                }
            }
            .interactiveDismissDisabled(saving)
        }
        .tint(Theme.textPrimary)
    }

    private var channelChoices: [(id: String, name: String, detail: String?)] {
        let available = channels.filter { !$0.isArchived && !$0.isPending }
        let others = Set(server?.channelIDs ?? []).subtracting(available.map(\.id)).sorted()
        return available.map { ($0.id, $0.name, capabilities.compatibilityLabel(for: $0)) } + others.map { id in
            (id, channels.first(where: { $0.id == id })?.name ?? id, nil)
        }
    }

    private func channelSelection(for id: String) -> Binding<Bool> {
        Binding(get: { channelIDs.contains(id) }, set: { selected in
            if selected { channelIDs.insert(id) } else { channelIDs.remove(id) }
        })
    }

    private var canSave: Bool {
        guard !trimmed(name).isEmpty, MCPServerUpdate.isHTTPSAddress(trimmed(url)) else { return false }
        if auth == .bearer { return keepsBearer || !trimmed(token).isEmpty }
        return MCPServerUpdate.validOAuthCredentials(clientID: supplied(clientID), clientSecret: supplied(clientSecret),
                                                     issuer: supplied(clientIssuer))
    }

    private var sameEndpoint: Bool { server?.url == trimmed(url) && server?.auth == auth }

    private var keepsBearer: Bool { sameEndpoint && server?.authenticated == true }

    private func trimmed(_ value: String) -> String { value.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func supplied(_ value: String) -> String? {
        let clean = trimmed(value)
        return clean.isEmpty ? nil : clean
    }

    private func save() {
        guard !saving, canSave else { return }
        let update = MCPServerUpdate(name: trimmed(name) == server?.name ? nil : trimmed(name),
                                     url: trimmed(url) == server?.url ? nil : trimmed(url),
                                     auth: auth == server?.auth ? nil : auth,
                                     enabled: server == nil ? true : nil,
                                     main: shareMain == server?.main ? nil : shareMain,
                                     channels: channelIDs == server.map({ Set($0.channelIDs) }) ? nil : channelIDs.sorted(),
                                     token: auth == .bearer ? supplied(token) : nil,
                                     client_id: auth == .oauth ? supplied(clientID) : nil,
                                     client_secret: auth == .oauth ? supplied(clientSecret) : nil,
                                     client_issuer: auth == .oauth ? supplied(clientIssuer) : nil,
                                     private: allowsPrivateHost == server?.allowsPrivateHost ? nil : allowsPrivateHost,
                                     private_ca_pem: sameEndpoint && removeCA ? "" : supplied(privateCA))
        saving = true
        failure = nil
        Task {
            defer { saving = false }
            do {
                let saved = try await api.saveMCPServer(update, id: server?.id)
                dismiss()
                onSave(saved)
            } catch {
                failure = error.localizedDescription
            }
        }
    }
}

struct MCPOAuthReply: Encodable, Sendable {
    let state: String
    let code: String?
    let iss: String?
    let error: String?

    init(callback: URL) throws {
        guard let components = URLComponents(url: callback, resolvingAgainstBaseURL: false),
              components.scheme == "switchboard", components.host == "mcp-oauth", components.path == "/callback",
              components.user == nil, components.password == nil, components.port == nil,
              components.fragment == nil else {
            throw APIError(message: "The authorization callback address is invalid.")
        }
        let parameters = components.queryItems ?? []
        let states = parameters.filter { $0.name == "state" }
        let codes = parameters.filter { $0.name == "code" }
        let errors = parameters.filter { $0.name == "error" }
        let issuers = parameters.filter { $0.name == "iss" }
        guard states.count == 1, let state = states.first?.value, !state.isEmpty,
              codes.count + errors.count == 1, let outcome = (codes.first ?? errors.first)?.value, !outcome.isEmpty,
              issuers.count <= 1 else {
            throw APIError(message: "The authorization callback is incomplete.")
        }
        self.state = state
        self.code = codes.isEmpty ? nil : outcome
        self.iss = issuers.first?.value
        self.error = errors.isEmpty ? nil : outcome
    }
}

@MainActor
private final class MCPOAuthBrowser: NSObject, ASWebAuthenticationPresentationContextProviding {
    private var session: ASWebAuthenticationSession?
    private var window: UIWindow?

    func authenticate(at url: URL) async throws -> URL {
        guard let window = UIApplication.shared.connectedScenes
            .compactMap({ $0 as? UIWindowScene })
            .first(where: { $0.activationState == .foregroundActive })?.keyWindow else {
            throw APIError(message: "Bring Switchboard to the foreground to authorize this connection.")
        }
        self.window = window
        defer {
            session = nil
            self.window = nil
        }
        return try await withCheckedThrowingContinuation { continuation in
            let session = ASWebAuthenticationSession(url: url, callbackURLScheme: "switchboard") { callback, error in
                if let callback {
                    continuation.resume(returning: callback)
                } else {
                    continuation.resume(throwing: error ?? APIError(message: "No authorization callback was received."))
                }
            }
            session.presentationContextProvider = self
            self.session = session
            if !session.start() {
                continuation.resume(throwing: APIError(message: "Could not open the authorization browser."))
            }
        }
    }

    func presentationAnchor(for session: ASWebAuthenticationSession) -> ASPresentationAnchor {
        window ?? ASPresentationAnchor()
    }
}
