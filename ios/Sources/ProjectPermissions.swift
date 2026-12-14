import SwiftUI

struct ProjectPermissionRule: Codable, Identifiable, Sendable {
    let id: String
    let project: String
    let tool: String
    let target: String
}

struct RememberedProjectPermission: Decodable, Identifiable, Sendable {
    let id: String
    let task: String
    let worker: String
    let project: String
    let tool: String
    let target: String
    let expires: String
}

extension API {
    func rememberedProjectPermissions() async throws -> [RememberedProjectPermission] {
        try await call("GET", "/project-permissions/grants")
    }

    func revokeRememberedProjectPermission(_ grant: RememberedProjectPermission) async throws {
        let _: EmptyReply = try await call("DELETE", "/project-permissions/grants/\(grant.id)")
    }

    func projectPermissionRules() async throws -> [ProjectPermissionRule] {
        try await call("GET", "/project-permissions/rules")
    }

    func addProjectPermission(_ rule: ProjectPermissionRule) async throws {
        let _: ProjectPermissionRule = try await call("POST", "/project-permissions/rules", body: rule)
    }

    func revokeProjectPermission(_ rule: ProjectPermissionRule) async throws {
        let _: ProjectPermissionRule = try await call("DELETE", "/project-permissions/rules/\(rule.id)")
    }
}

struct ProjectPermissionsSheet: View {
    let api: API
    @Environment(\.dismiss) private var dismiss
    @State private var rules: [ProjectPermissionRule] = []
    @State private var remembered: [RememberedProjectPermission] = []
    @State private var projects: [ProjectFolder] = []
    @State private var project = ""
    @State private var tool = "read"
    @State private var target = ""
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if rules.isEmpty {
                        Text("No standing rules").foregroundStyle(.secondary)
                    }
                    ForEach(rules) { rule in
                        VStack(alignment: .leading, spacing: 4) {
                            Text(verbatim: "\(rule.tool) \(rule.target)")
                            Text(verbatim: rule.project).font(.footnote).foregroundStyle(.secondary)
                        }
                        .swipeActions {
                            Button("Revoke", role: .destructive) {
                                Task { await change { try await api.revokeProjectPermission(rule) } }
                            }
                            .disabled(busy)
                        }
                    }
                } header: {
                    Text("Standing rules")
                } footer: {
                    Text("A rule applies to one project, action and target. Removing a file still requires your approval.")
                }
                Section("Remembered reads") {
                    if remembered.isEmpty {
                        Text("No remembered reads").foregroundStyle(.secondary)
                    }
                    ForEach(remembered) { grant in
                        VStack(alignment: .leading, spacing: 4) {
                            Text(verbatim: "\(grant.tool) \(grant.target)")
                            Text(verbatim: "\(grant.project) · Worker \(grant.worker) · Task \(grant.task)")
                                .font(.footnote).foregroundStyle(.secondary)
                            if let expiry = ServerTime.parse(grant.expires) {
                                Text("Expires when the task ends or at \(expiry.formatted(date: .abbreviated, time: .shortened)).")
                                    .font(.footnote).foregroundStyle(.secondary)
                            }
                            Button("Revoke remembered read", role: .destructive) {
                                Task { await change { try await api.revokeRememberedProjectPermission(grant) } }
                            }
                            .buttonStyle(.borderless)
                            .disabled(busy)
                        }
                    }
                }
                Section("Add a rule") {
                    Picker("Project", selection: $project) {
                        Text("Choose a project").tag("")
                        ForEach(projects) { project in
                            Text(verbatim: project.path).tag(project.path)
                        }
                    }
                    .accessibilityIdentifier("project-rule-project")
                    Picker("Action", selection: $tool) {
                        Text("Read file").tag("read")
                        Text("Create file").tag("write")
                        Text("Edit file").tag("edit")
                        Text("Remove file with approval").tag("remove")
                        Text("Run Go tests").tag("go.test")
                        Text("Build Go packages").tag("go.build")
                    }
                    TextField("Project-relative target", text: $target)
                        .accessibilityIdentifier("project-rule-target")
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    Button("Add rule") {
                        let rule = ProjectPermissionRule(id: "", project: project, tool: tool, target: target)
                        Task {
                            await change { try await api.addProjectPermission(rule) }
                            if error == nil { target = "" }
                        }
                    }
                    .disabled(busy || project.isEmpty || target.isEmpty)
                }
                if let error {
                    Text(error).foregroundStyle(.red)
                }
            }
            .navigationTitle("Project permissions")
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task {
                await change { projects = try await api.folders() }
            }
        }
    }

    private func change(_ operation: () async throws -> Void) async {
        busy = true
        defer { busy = false }
        error = nil
        do {
            try await operation()
            rules = try await api.projectPermissionRules()
            remembered = (try? await api.rememberedProjectPermissions()) ?? []
        } catch {
            self.error = error.localizedDescription
        }
    }
}
