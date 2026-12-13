import SwiftUI
import VisionKit

/// Shown until this iPhone is paired with a server. Pairing needs the link
/// `switchboard pair` makes on the Mac: scanned in the app, scanned with the
/// Camera app (it opens switchboard:// links here), or pasted.
struct PairView: View {
    var incoming: PairLink?
    let onPaired: (Pairing, String) -> Void

    @State private var pending: PairLink?
    @State private var scanning = false
    @State private var working = false
    @State private var error: String?
    @State private var typed = ""

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text("On the Mac, run:")
                    Text("switchboard pair").font(.body.monospaced())
                    Text("then scan the code it shows. It works once, for 10 minutes.")
                        .foregroundStyle(.secondary)
                }
                if let pending {
                    Section {
                        // Every address in the code; the first that answers is used.
                        LabeledContent(pending.urls.count > 1 ? "Addresses" : "Server",
                                       value: pending.urls.map { $0.replacingOccurrences(of: "https://", with: "") }
                                           .joined(separator: "\n"))
                        LabeledContent("Server key", value: String(pending.pin.prefix(12)))
                        Text("The Mac printed the same key. Pair only if they match.")
                            .font(.footnote).foregroundStyle(.secondary)
                        Button {
                            Task { await claim(pending) }
                        } label: {
                            HStack {
                                Text("Pair this iPhone").bold()
                                if working { Spacer(); ProgressView() }
                            }
                        }
                        .disabled(working)
                        Button("Cancel", role: .cancel) { self.pending = nil }
                    } header: {
                        Text("Pair with this server?")
                    }
                } else {
                    Section {
                        if DataScannerViewController.isSupported {
                            Button {
                                scanning = true
                            } label: {
                                Label("Scan the pairing code", systemImage: "qrcode.viewfinder")
                            }
                        }
                        PasteButton(payloadType: String.self) { items in
                            Task { @MainActor in found(items.first ?? "") }
                        }
                        TextField("or type the switchboard://pair link", text: $typed)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .onSubmit { found(typed) }
                    }
                }
                if let error {
                    Section { Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.red) }
                }
            }
            .navigationTitle("Pair with your Mac")
            .sheet(isPresented: $scanning) {
                QRScanner { text in
                    scanning = false
                    found(text)
                }
                .ignoresSafeArea()
            }
            .onAppear { if let incoming { pending = incoming } }
            .onChange(of: incoming) { _, link in if let link { pending = link } }
            .task {
                // Simulator test switch: SB_PAIR=<link> pairs without asking.
                if let env = ProcessInfo.processInfo.environment["SB_PAIR"], let link = PairLink(env) {
                    await claim(link)
                }
            }
        }
    }

    private func found(_ text: String) {
        if let link = PairLink(text) {
            pending = link
            error = nil
        } else {
            error = "That isn't a pairing link. It starts with switchboard://pair"
        }
    }

    private func claim(_ link: PairLink) async {
        working = true
        defer { working = false }
        do {
            let (p, token) = try await link.claim(name: "iPhone")
            onPaired(p, token)
        } catch {
            self.error = "Couldn't pair: \(error.localizedDescription)"
            pending = nil
        }
    }
}

/// The camera, looking for a switchboard://pair QR code.
struct QRScanner: UIViewControllerRepresentable {
    let onFound: (String) -> Void

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let vc = DataScannerViewController(
            recognizedDataTypes: [.barcode(symbologies: [.qr])],
            qualityLevel: .balanced,
            isHighlightingEnabled: true
        )
        vc.delegate = context.coordinator
        try? vc.startScanning()
        return vc
    }

    func updateUIViewController(_ vc: DataScannerViewController, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(onFound: onFound) }

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        let onFound: (String) -> Void
        private var done = false
        init(onFound: @escaping (String) -> Void) { self.onFound = onFound }

        func dataScanner(_ scanner: DataScannerViewController, didAdd items: [RecognizedItem], allItems: [RecognizedItem]) {
            for item in items {
                if case .barcode(let code) = item, let text = code.payloadStringValue,
                   text.hasPrefix("switchboard://pair"), !done {
                    done = true
                    scanner.stopScanning()
                    onFound(text)
                    return
                }
            }
        }
    }
}

/// The paired server presented another key (ServerTrust): its certificate was
/// rotated (switchboard cert rotate), or this address is another server now
/// (another network). Nothing is sent to it. Pair again, or try again.
struct KeyChangedView: View {
    let pairing: Pairing
    let onPairAgain: () -> Void
    let onRetry: () -> Void

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Label("Server certificate changed", systemImage: "lock.trianglebadge.exclamationmark")
                        .font(.headline).foregroundStyle(.red)
                    Text("The server at \(pairing.url) answered with a different key than the one this iPhone paired with (\(pairing.shortPin)). Nothing was sent to it.")
                    Text("If you rotated the server's certificate (switchboard cert rotate), pair again: run switchboard pair on the Mac and scan the new code. If you didn't, you may be on another network where that address is a different device.")
                        .font(.footnote).foregroundStyle(.secondary)
                }
                Section {
                    Button("Pair again", action: onPairAgain).bold()
                        .accessibilityIdentifier("pair-again")
                    Button("Try again", action: onRetry)
                }
            }
            .navigationTitle("Can't trust the server")
        }
    }
}
