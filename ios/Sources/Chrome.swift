import SwiftUI

// OWNER: agent "chat" (docs/duet-ui.md). Top bar and bottom tab bar.
//
// Measured from the reference recording (pixels ÷ 3): round "glass"
// buttons on a near-black screen. Top: menu (48 pt), the logo (64 pt) or
// the channel's pill, and a 96 × 48 pill with apps and the profile. Bottom:
// a 302 × 60 pill with chat / tasks / make, the selected one in a lighter
// 97 × 48 pill, and a 60 pt round sessions button 8 pt to its right.

/// The dark, slightly lit fill of the reference's round buttons and pills.
struct Glass<S: InsettableShape>: View {
    let shape: S
    var fill = Color(red: 35 / 255, green: 34 / 255, blue: 33 / 255)

    var body: some View {
        shape.fill(fill)
            .overlay(shape.strokeBorder(
                LinearGradient(colors: [.white.opacity(0.17), .white.opacity(0.05), .white.opacity(0.1)],
                               startPoint: .top, endPoint: .bottom),
                lineWidth: 1))
            .shadow(color: .black.opacity(0.35), radius: 8, y: 3)
    }
}

/// Switchboard's logo: an orange disc with a white wave across it.
struct SwitchboardLogo: View {
    var size: CGFloat = 37

    var body: some View {
        Canvas { ctx, s in
            let w = s.width, h = s.height
            let d = w * 0.62
            ctx.fill(Path(ellipseIn: CGRect(x: (w - d) / 2 + w * 0.02, y: (h - d) / 2, width: d, height: d)),
                     with: .color(Theme.accent))
            var wave = Path()
            let y = h * 0.5
            wave.move(to: CGPoint(x: w * 0.03, y: y - h * 0.02))
            wave.addCurve(to: CGPoint(x: w * 0.5, y: y + h * 0.04),
                          control1: CGPoint(x: w * 0.2, y: y - h * 0.16),
                          control2: CGPoint(x: w * 0.33, y: y + h * 0.2))
            wave.addCurve(to: CGPoint(x: w * 0.97, y: y - h * 0.06),
                          control1: CGPoint(x: w * 0.67, y: y - h * 0.12),
                          control2: CGPoint(x: w * 0.82, y: y - h * 0.24))
            ctx.stroke(wave, with: .color(Color(red: 1, green: 0.97, blue: 0.94)),
                       style: StrokeStyle(lineWidth: w * 0.078, lineCap: .round))
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// Three rounded squares and a fourth set apart: "apps".
private struct AppsIcon: View {
    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 20
            let style = StrokeStyle(lineWidth: 1.7 * u, lineJoin: .round)
            func sq(_ x: CGFloat, _ y: CGFloat, _ side: CGFloat) -> Path {
                Path(roundedRect: CGRect(x: x * u, y: y * u, width: side * u, height: side * u), cornerRadius: 1.8 * u)
            }
            // The L of three cells: one outline, split inside.
            var l = Path()
            let c: CGFloat = 5.75, x0: CGFloat = 1, y0: CGFloat = 7.5
            l.move(to: CGPoint(x: (x0 + c) * u, y: y0 * u))
            l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u))
            l.addLine(to: CGPoint(x: (x0 + 2 * c) * u, y: (y0 + c) * u))
            l.addLine(to: CGPoint(x: (x0 + 2 * c) * u, y: (y0 + 2 * c) * u))
            l.addLine(to: CGPoint(x: x0 * u, y: (y0 + 2 * c) * u))
            l.addLine(to: CGPoint(x: x0 * u, y: y0 * u))
            l.closeSubpath()
            l.move(to: CGPoint(x: x0 * u, y: (y0 + c) * u)); l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u))
            l.move(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u)); l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + 2 * c) * u))
            ctx.stroke(l, with: .color(Theme.text), style: StrokeStyle(lineWidth: 1.7 * u, lineCap: .round, lineJoin: .round))
            ctx.stroke(sq(12.2, 1, 6.8), with: .color(Theme.text), style: style)
        }
        .frame(width: 26, height: 26)
    }
}

struct TopBar: View {
    let tab: DuetTab
    let channel: Channel?
    let pairing: Pairing
    let onMenu: () -> Void
    let onLogo: () -> Void
    let onUnpair: () -> Void

    var body: some View {
        ZStack {
            HStack(spacing: 0) {
                Button(action: onMenu) {
                    MenuGlyph()
                        .frame(width: 48, height: 48)
                        .background(Glass(shape: Circle()))
                }
                .buttonStyle(Pressable())
                .accessibilityLabel("Channels")
                Spacer()
                rightPill
            }
            center
        }
        .padding(.horizontal, 16)
        .frame(height: 68)
    }

    /// SB_CHANNEL (UI tests): the channel ChatScreen shows.
    private static let hook = ProcessInfo.processInfo.environment["SB_CHANNEL"].flatMap { $0.isEmpty ? nil : $0 }

    @ViewBuilder private var center: some View {
        if tab == .chat, let name = channel?.name ?? Self.hook.map({ $0 == "demo" ? ChatDemo.channel.name : $0 }) {
            HStack(spacing: 9) {
                Image(systemName: "checkmark.square")
                    .font(.system(size: 17))
                    .foregroundStyle(Theme.accent)
                    .frame(width: 28, height: 28)
                    .background(Theme.accent.opacity(0.12), in: Circle())
                Text(name)
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.text)
                    .lineLimit(1)
            }
            .padding(.leading, 9).padding(.trailing, 16)
            .frame(height: 48)
            .background(Glass(shape: Capsule()))
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("channelHeader")
            // Centered between the two side buttons, not on the screen.
            .padding(.leading, 56).padding(.trailing, 104)
            .transition(.scale(scale: 0.8).combined(with: .opacity))
        } else if tab == .chat {
            Button(action: onLogo) {
                SwitchboardLogo()
                    .frame(width: 64, height: 64)
                    .background(Glass(shape: Circle()))
            }
            .buttonStyle(Pressable())
            .accessibilityLabel("Switchboard")
            .transition(.scale(scale: 0.8).combined(with: .opacity))
        } else {
            Text(tab == .tasks ? "Tasks" : "Make")
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Theme.text)
        }
    }

    private var rightPill: some View {
        HStack(spacing: 0) {
            Button(action: onLogo) {
                AppsIcon()
                    .frame(width: 44, height: 44)
                    .overlay(alignment: .topTrailing) {
                        Circle().fill(Theme.accent).frame(width: 8, height: 8).offset(x: -3, y: 5)
                    }
            }
            .buttonStyle(Pressable())
            .accessibilityLabel("What Switchboard has access to")
            .padding(.leading, 4)
            Spacer(minLength: 0)
            Menu {
                Text(pairing.url)
                Button("Unpair", role: .destructive, action: onUnpair)
            } label: {
                Text("L")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.text)
                    .frame(width: 36, height: 36)
                    .background(Glass(shape: Circle(), fill: Color(red: 27 / 255, green: 26 / 255, blue: 25 / 255)))
            }
            .accessibilityLabel("Account")
            .padding(.trailing, 6)
        }
        .frame(width: 96, height: 48)
        .background(Glass(shape: Capsule()))
    }
}

/// Three lines, the last one shorter, as in the reference's menu button.
private struct MenuGlyph: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            Capsule().frame(width: 18, height: 1.8)
            Capsule().frame(width: 18, height: 1.8)
            Capsule().frame(width: 9, height: 1.8)
        }
        .foregroundStyle(Theme.text)
    }
}

/// A light press: the button dims and shrinks a little.
struct Pressable: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .opacity(configuration.isPressed ? 0.85 : 1)
            .animation(.spring(duration: 0.2), value: configuration.isPressed)
    }
}

/// ✓— over ○—: the tasks glyph.
private struct TasksGlyph: View {
    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 22
            let st = StrokeStyle(lineWidth: 1.7 * u, lineCap: .round, lineJoin: .round)
            var p = Path()
            p.move(to: CGPoint(x: 2 * u, y: 5.5 * u))
            p.addLine(to: CGPoint(x: 4.5 * u, y: 8 * u))
            p.addLine(to: CGPoint(x: 8.5 * u, y: 2.5 * u))
            p.move(to: CGPoint(x: 12 * u, y: 6 * u)); p.addLine(to: CGPoint(x: 20 * u, y: 6 * u))
            p.move(to: CGPoint(x: 12 * u, y: 16 * u)); p.addLine(to: CGPoint(x: 20 * u, y: 16 * u))
            p.addEllipse(in: CGRect(x: 2 * u, y: 13 * u, width: 6 * u, height: 6 * u))
            ctx.stroke(p, with: .foreground, style: st)
        }
        .frame(width: 22, height: 22)
    }
}

struct TabBar: View {
    @Binding var tab: DuetTab
    let onSessions: () -> Void
    @Namespace private var selection

    var body: some View {
        HStack(spacing: 8) {
            HStack(spacing: 0) {
                item(.chat, "Chat") {
                    Image(systemName: "message.fill")
                        .font(.system(size: 20))
                }
                item(.tasks, "Tasks") {
                    TasksGlyph()
                        .overlay(alignment: .topTrailing) {
                            Circle().fill(Color(red: 200 / 255, green: 82 / 255, blue: 56 / 255))
                                .frame(width: 8, height: 8)
                                .offset(x: 10, y: -8)
                        }
                }
                item(.make, "Make") {
                    Image(systemName: "square.and.pencil").font(.system(size: 19))
                }
            }
            .padding(4)
            .frame(height: 60)
            .background(Glass(shape: Capsule(), fill: Color(red: 20 / 255, green: 20 / 255, blue: 20 / 255)))

            Button(action: onSessions) {
                LaptopGlyph()
                    .foregroundStyle(Color(red: 186 / 255, green: 183 / 255, blue: 175 / 255))
                    .frame(width: 60, height: 60)
                    .background(Glass(shape: Circle(), fill: Color(red: 20 / 255, green: 20 / 255, blue: 20 / 255)))
            }
            .buttonStyle(Pressable())
            .accessibilityLabel("Sessions")
        }
        .padding(.horizontal, 16)
        .padding(.top, 13)
        // The reference goes to black under the bars.
        .background(Color.black.ignoresSafeArea(edges: .bottom))
    }

    private func item<Icon: View>(_ t: DuetTab, _ label: String, @ViewBuilder icon: () -> Icon) -> some View {
        Button {
            withAnimation(.spring(duration: 0.35, bounce: 0.15)) { tab = t }
        } label: {
            icon()
                .foregroundStyle(tab == t ? Color(red: 235 / 255, green: 235 / 255, blue: 231 / 255)
                                 : Color(red: 186 / 255, green: 183 / 255, blue: 175 / 255))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background {
                    if tab == t {
                        Glass(shape: Capsule(), fill: Color(red: 40 / 255, green: 40 / 255, blue: 39 / 255))
                            .matchedGeometryEffect(id: "selected", in: selection)
                    }
                }
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityAddTraits(tab == t ? .isSelected : [])
    }
}

/// A laptop in outline: the screen, and a base wider than it.
private struct LaptopGlyph: View {
    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 24
            let st = StrokeStyle(lineWidth: 1.6 * u, lineCap: .round, lineJoin: .round)
            ctx.stroke(Path(roundedRect: CGRect(x: 3.5 * u, y: 4 * u, width: 17 * u, height: 11.5 * u), cornerRadius: 1.6 * u),
                       with: .foreground, style: st)
            ctx.stroke(Path(roundedRect: CGRect(x: 1.5 * u, y: 15.5 * u, width: 21 * u, height: 3.5 * u), cornerRadius: 1.2 * u),
                       with: .foreground, style: st)
        }
        .frame(width: 22, height: 22)
    }
}
