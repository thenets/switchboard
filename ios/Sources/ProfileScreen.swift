import SwiftUI

// Luiz's profile (docs/contract.md "Profile"): his name, what spoken lines
// call him, how his name sounds and their language. The server keeps it;
// the main session addresses him by it and the goodbye line uses it. A row
// on the access page opens this screen; only the owner changes it.

/// `GET /profile`, `POST /profile`.
struct OwnerProfile: Codable, Sendable, Equatable {
    var name: String
    var callMe: String
    var pronunciation: String?
    var language: String

    enum CodingKeys: String, CodingKey {
        case name, pronunciation, language
        case callMe = "call_me"
    }

    /// "Luiz · call me Lu", or what to set.
    var summary: String {
        if name.isEmpty && callMe.isEmpty { return "Your name and what to call you" }
        if callMe.isEmpty || callMe == name { return name }
        return name.isEmpty ? "Call me \(callMe)" : "\(name) · call me \(callMe)"
    }
}

/// A change: absent fields keep their value, "" clears one.
struct ProfileUpdate: Encodable, Sendable, Equatable {
    var name: String?
    var callMe: String?
    var pronunciation: String?
    var language: String?

    enum CodingKeys: String, CodingKey {
        case name, pronunciation, language
        case callMe = "call_me"
    }

    /// What changed from `old` to the fields as typed. "Call me" equal to
    /// the name is stored empty, so it follows the name.
    static func from(_ old: OwnerProfile, name: String, callMe: String, pronunciation: String, language: String) -> ProfileUpdate {
        let t = { (s: String) in s.trimmingCharacters(in: .whitespacesAndNewlines) }
        let (n, c, p, l) = (t(name), t(callMe), t(pronunciation), t(language))
        var u = ProfileUpdate()
        if n != old.name { u.name = n }
        let oldCall = old.callMe == old.name ? "" : old.callMe
        let newCall = c == n ? "" : c
        if newCall != oldCall { u.callMe = newCall }
        if p != (old.pronunciation ?? "") { u.pronunciation = p }
        if l != old.language { u.language = l }
        return u
    }

    var isEmpty: Bool { self == ProfileUpdate() }
}

extension API {
    func profile() async throws -> OwnerProfile {
        try await call("GET", "/profile")
    }

    func setProfile(_ update: ProfileUpdate) async throws -> OwnerProfile {
        try await call("POST", "/profile", body: update)
    }
}

/// The access page's "Profile" section: one row, the screen behind it.
struct ProfileAccessRow: View {
    let api: API
    @State private var profile: OwnerProfile?
    @State private var editing = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("You")
                .typeStyle(Typography.sectionLabel)
                .foregroundStyle(Theme.textSecondary)
                .padding(.leading, Theme.marginScreen + Theme.groupPadH)
                .padding(.top, 33)
            Button { editing = true } label: {
                HStack(spacing: 0) {
                    Image(systemName: "person.crop.circle")
                        .font(.system(size: Theme.glyphRow + 2))
                        .foregroundStyle(Theme.iconSecondary)
                        .frame(width: 24)
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Profile").typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                        Text(profile?.summary ?? "…")
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(Theme.textSecondary)
                            .lineLimit(1)
                    }
                    .padding(.leading, 12)
                    Spacer(minLength: 8)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.iconSecondary)
                        .frame(width: 21, alignment: .trailing)
                }
                .padding(.horizontal, Theme.groupPadH)
                .frame(minHeight: 72)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("access-profile")
            .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.cardGrouped))
            .padding(.horizontal, Theme.marginScreen)
            .padding(.top, 12)
        }
        .task { profile = try? await api.profile() }
        .sheet(isPresented: $editing) {
            ProfileScreen(api: api, profile: profile) { profile = $0 }
        }
    }
}

/// Edit the profile: name, "call me", pronunciation, language.
struct ProfileScreen: View {
    let api: API
    let saved: (OwnerProfile) -> Void
    @Environment(\.dismiss) private var dismiss

    @State private var original: OwnerProfile
    @State private var name: String
    @State private var callMe: String
    @State private var pronunciation: String
    @State private var language: String
    @State private var saving = false
    @State private var problem: String?

    static let languages = ["English", "Portuguese"]
    private static let empty = OwnerProfile(name: "", callMe: "", pronunciation: nil, language: "English")

    init(api: API, profile: OwnerProfile?, saved: @escaping (OwnerProfile) -> Void) {
        self.api = api
        self.saved = saved
        let p = profile ?? Self.empty
        _original = State(initialValue: p)
        _name = State(initialValue: p.name)
        // Empty while it follows the name (the name shows as its prompt).
        _callMe = State(initialValue: p.callMe == p.name ? "" : p.callMe)
        _pronunciation = State(initialValue: p.pronunciation ?? "")
        _language = State(initialValue: p.language)
    }

    private var update: ProfileUpdate {
        .from(original, name: name, callMe: callMe, pronunciation: pronunciation, language: language)
    }

    var body: some View {
        VStack(spacing: 0) {
            header.padding(.top, 14)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    field("Name", text: $name, prompt: "Your name", id: "profileName")
                    field("Call me", text: $callMe, prompt: name.isEmpty ? "What to call you" : name, id: "profileCallMe")
                    note("Spoken lines use it, like “Okay, bye \(callMe.isEmpty ? (name.isEmpty ? "Luiz" : name) : callMe).”")
                    field("Pronunciation", text: $pronunciation, prompt: "Optional, e.g. LOO-eez", id: "profilePronunciation")
                    Text("Spoken language")
                        .typeStyle(Typography.subhead)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.leading, 32)
                        .padding(.top, 22)
                    Picker("Spoken language", selection: $language) {
                        ForEach(languageChoices, id: \.self) { Text($0) }
                    }
                    .pickerStyle(.segmented)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
                    if let problem {
                        Text(problem)
                            .typeStyle(Typography.subhead)
                            .foregroundStyle(Theme.destructive)
                            .padding(.horizontal, 32)
                            .padding(.top, 14)
                    }
                }
                .padding(.top, 20)
            }
        }
        .presentationDetents([.large])
        .presentationBackground(Color(white: 21 / 255))
        .presentationCornerRadius(40)
    }

    private var languageChoices: [String] {
        Self.languages.contains(language) ? Self.languages : Self.languages + [language]
    }

    private var header: some View {
        ZStack {
            Text("Profile")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Theme.text)
            HStack {
                capsule("Cancel", on: true) { dismiss() }
                Spacer()
                capsule("Save", on: !update.isEmpty && !saving) { Task { await save() } }
                    .accessibilityIdentifier("profileSave")
            }
        }
        .padding(.horizontal, 16)
        .frame(height: 43)
    }

    private func capsule(_ label: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: 17))
                .foregroundStyle(on ? Theme.text : Theme.text.opacity(0.35))
                .padding(.horizontal, 17)
                .frame(height: 43)
                .background(Capsule().fill(Color(white: 41 / 255)))
                .overlay(Capsule().stroke(Color.white.opacity(0.07), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .allowsHitTesting(on)
    }

    private func field(_ label: String, text: Binding<String>, prompt: String, id: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(label)
                .typeStyle(Typography.subhead)
                .foregroundStyle(Theme.textSecondary)
                .padding(.leading, 16)
            TextField(label, text: text, prompt: Text(prompt).foregroundStyle(Theme.textPlaceholder))
                .font(.system(size: 17))
                .foregroundStyle(Theme.text)
                .textInputAutocapitalization(.words)
                .autocorrectionDisabled()
                .padding(.horizontal, 16)
                .frame(height: 51)
                .background(Capsule().fill(Color(white: 29 / 255)))
                .accessibilityIdentifier(id)
        }
        .padding(.horizontal, 16)
        .padding(.top, 14)
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .typeStyle(Typography.subhead)
            .foregroundStyle(Theme.textSecondary)
            .padding(.horizontal, 32)
            .padding(.top, 8)
    }

    private func save() async {
        saving = true
        defer { saving = false }
        do {
            let p = try await api.setProfile(update)
            saved(p)
            dismiss()
        } catch {
            problem = error.localizedDescription
        }
    }
}
