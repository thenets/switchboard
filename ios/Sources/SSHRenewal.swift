import LocalAuthentication
import SwiftUI

private struct SSHBinding: Codable {
    let device, server_id, ca_fingerprint: String
    let point: Data
}

private struct SSHStatus: Decodable {
    let device, server_id, ca_fingerprint: String
    let serial: UInt64
    let expires_at: String?
    let needs_renewal: Bool
}

private struct SSHRequest: Decodable {
    let id, server_id, deadline: String
    let public_key: Data
    let serial: UInt64
}

// Inactive includes the biometric sheet. Only background arms another open.
struct SSHOpenGate {
    private var armed = true
    mutating func open(_ phase: ScenePhase) -> Bool {
        if phase == .background { armed = true }
        guard phase == .active, armed else { return false }
        armed = false
        return true
    }
}

@MainActor @Observable final class SSHRenewal {
    private var gate = SSHOpenGate()
    private var job: Task<Void, Never>?
    private var context: LAContext?
    private var epoch = 0
    private var status: SSHStatus?
    private(set) var prompt: String?
    private(set) var message: String?
    private(set) var confirmation: String?
    var busy: Bool { job != nil }
    var supportsMachineEnrollment: Bool { status != nil }
    var canEnroll: Bool { status?.device == "" }
    var expiry: Date? { status?.expires_at.flatMap { ISO8601DateFormatter().date(from: $0) } }

    func scene(_ phase: ScenePhase, api: API, pairing: Pairing) {
        if phase == .background { stop() }
        if gate.open(phase) { start(api, pairing) }
    }

    func stop() {
        epoch += 1
        prompt = nil
        job?.cancel()
        job = nil
        context?.invalidate()
        context = nil
    }

    private func foreground() throws {
        try Task.checkCancellation()
        guard UIApplication.shared.applicationState == .active else { throw SSHSigningKey.Failure.cancelled }
    }

    func start(_ api: API, _ pairing: Pairing, enroll: Bool = false) {
        guard job == nil, pairing.device != "offline" else { return }
        let current = epoch
        job = Task {
            defer {
                if epoch == current {
                    prompt = nil
                    context?.invalidate()
                    context = nil
                    job = nil
                }
            }
            message = nil
            do {
                try foreground()
                try await refresh(api, pairing, enroll: enroll)
            } catch {
                if !Task.isCancelled { message = error.localizedDescription }
            }
        }
    }

    private func refresh(_ api: API, _ pairing: Pairing, enroll: Bool) async throws {
        let storage = "ssh.ca." + pairing.pin
        let defaults = UserDefaults.standard
        let current: SSHStatus = try await api.call("GET", "/ssh/status")
        try foreground()
        status = current
        if current.device.isEmpty {
            if enroll {
                let point = try SSHSigningKey.enroll(pin: pairing.pin)
                let binding: SSHBinding = try await api.call("POST", "/ssh/enrollments", body: ["point": point])
                try foreground()
                let fp = SSHCertificate.fingerprint(SSHCertificate.caBlob(point))
                guard binding.device == pairing.device, binding.point == point, binding.ca_fingerprint == fp,
                      UUID(uuidString: binding.server_id)?.uuidString.lowercased() == binding.server_id
                else { throw SSHCertificate.Failure.invalid }
                defaults.set(try JSONEncoder().encode(binding), forKey: storage)
                confirmation = "Run switchboard ssh-confirm on the server. If the device and CA fingerprint match, run\nswitchboard ssh-confirm \(pairing.device) \(fp)"
            }
            return
        }
        confirmation = nil
        guard current.device == pairing.device else {
            message = "Another device signs for this server."
            return
        }
        guard let data = defaults.data(forKey: storage),
              let pin = try? JSONDecoder().decode(SSHBinding.self, from: data),
              pin.device == pairing.device, pin.server_id == current.server_id,
              pin.ca_fingerprint == current.ca_fingerprint else { throw SSHSigningKey.Failure.unavailable }

        // Refresh even with more than six hours left.
        let request: SSHRequest = try await api.call("POST", "/ssh/renewals")
        try foreground()
        let counter = storage + ".serial"
        guard request.server_id == pin.server_id, request.serial > current.serial,
              request.serial > (UInt64(defaults.string(forKey: counter) ?? "") ?? 0),
              request.id.utf8.count == 32, request.id.allSatisfy({ $0.isASCII && $0.isHexDigit }),
              request.public_key.count == 32,
              let deadline = ISO8601DateFormatter().date(from: request.deadline),
              abs(deadline.timeIntervalSinceNow - 300) <= 61
        else { throw APIError(message: "Invalid SSH renewal request. Check the server clock and enrollment.") }
        let server = URL(string: pairing.url)?.host ?? pairing.url
        let fp = SSHCertificate.keyFingerprint(request.public_key)
        let reason = "Allow \(server) SSH access to all enrolled accounts for 24 hours. Key \(fp)"
        // Face ID may shorten the system subtitle. Keep the full request
        // visible behind it until authentication completes.
        prompt = reason
        let auth = LAContext()
        context = auth
        let key = try await SSHSigningKey.authorize(pin: pairing.pin, expected: pin.point, context: auth, reason: reason)
        // Face ID can finish just before the application becomes active.
        while UIApplication.shared.applicationState == .inactive && Date() < deadline {
            try await Task.sleep(for: .milliseconds(50))
        }
        try foreground()
        prompt = nil
        guard Date() < deadline else { throw APIError(message: "SSH renewal request expired.") }
        defaults.set(String(request.serial), forKey: counter)
        let certificate = try SSHCertificate.issue(server: pin.server_id, serial: request.serial,
            key: request.public_key, point: pin.point, start: UInt64(Date().timeIntervalSince1970)) {
                try SSHSigningKey.sign($0, with: key)
            }
        auth.invalidate()
        func upload() async throws -> SSHStatus {
            try await api.call("POST", "/ssh/renewals/" + request.id, body: ["certificate": certificate])
        }
        let receipt: SSHStatus
        do {
            receipt = try await upload()
        } catch let error as URLError where [.networkConnectionLost, .timedOut].contains(error.code) {
            // A lost response is safe to retry with the identical certificate.
            try foreground()
            receipt = try await upload()
        }
        try Task.checkCancellation()
        guard receipt.serial == request.serial, receipt.server_id == pin.server_id,
              receipt.ca_fingerprint == pin.ca_fingerprint, receipt.device == pin.device,
              receipt.expires_at != nil else { throw SSHCertificate.Failure.invalid }
        status = receipt
    }
}

struct SSHAccessRow: View {
    @Environment(SSHRenewal.self) private var renewal
    let api: API
    let pairing: Pairing

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Machine SSH").typeStyle(Typography.sectionLabel)
            if let expiry = renewal.expiry {
                Text("SSH access expires at \(expiry.formatted())")
            }
            if let message = renewal.message { Text(message) }
            if let confirmation = renewal.confirmation { Text(confirmation).textSelection(.enabled) }
            if renewal.canEnroll {
                Button("Enroll this signing iPhone") { renewal.start(api, pairing, enroll: true) }
            }
            Button(renewal.confirmation == nil ? "Retry renewal" : "Check confirmation") {
                renewal.start(api, pairing)
            }
        }
        .disabled(renewal.busy)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(Theme.marginScreen)
    }
}
