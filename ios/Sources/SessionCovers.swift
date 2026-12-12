import SwiftUI

// The two presentations the system cover can't give with the measured
// curves (sessions.md §1 Motion, §2 Motion; video2-motion.md §6.3):
//
// - `sessionsCover`: the Sessions list slides up full width on
//   `motion.cover` (0.5/0.15, a visible settle) over `scrimCover` (0.24),
//   and down on the same spring; the page behind is not scaled.
// - `sessionPageSlideUp`: the session page with no source card slides up
//   on `motion.slideUp` over a 0.33 black scrim, no backdrop scale, its top
//   corners `radiusDisplay` while it moves, the page grabber at y 66.
//   Pulled down, it follows the finger and goes back down.
//
// Both present a clear full-screen cover without the system animation and
// move their content by hand. Inside, `closeCover` (not `dismiss`) runs
// the animated close. AppShell owns where these are attached.

extension EnvironmentValues {
    /// Closes the hand-animated cover this view is in; nil outside one.
    @Entry var closeCover: (@MainActor () -> Void)? = nil
}

extension View {
    /// The Sessions list as a full-screen cover on `motion.cover` over `scrimCover`.
    /// `onDismissed` runs once it is gone (present the next screen then).
    func sessionsCover<C: View>(isPresented: Binding<Bool>, onDismissed: (() -> Void)? = nil,
                                @ViewBuilder content: @escaping () -> C) -> some View {
        modifier(HandCover(isPresented: isPresented, spring: Motion.cover, scrim: Theme.scrimCover,
                           rounded: true, grabber: false, onDismissed: onDismissed, cover: content))
    }

    /// The session page sliding up from the bottom when there is no source
    /// card to zoom from (`motion.slideUp`, scrim 0.33, no scale).
    func sessionPageSlideUp<Item: Identifiable, C: View>(item: Binding<Item?>, onDismissed: (() -> Void)? = nil,
                                                         @ViewBuilder content: @escaping (Item) -> C) -> some View {
        modifier(HandCover(isPresented: Binding(get: { item.wrappedValue != nil },
                                                set: { if !$0 { item.wrappedValue = nil } }),
                           spring: Motion.slideUp.spring,
                           scrim: Color.black.opacity(Motion.slideUp.scrimOpacity),
                           rounded: true, grabber: true, onDismissed: onDismissed) {
            if let i = item.wrappedValue { content(i) }
        })
    }
}

/// A full-screen cover presented without the system's animation, whose
/// content slides by hand on `spring` over `scrim`.
private struct HandCover<C: View>: ViewModifier {
    @Binding var isPresented: Bool
    let spring: SpringToken
    let scrim: Color
    let rounded: Bool
    let grabber: Bool
    let onDismissed: (() -> Void)?
    @ViewBuilder let cover: () -> C

    /// The system cover is up (it stays up while the content slides out).
    @State private var mounted = false
    /// The content is at rest on screen.
    @State private var up = false
    @State private var drag: CGFloat = 0

    func body(content: Content) -> some View {
        content
            .fullScreenCover(isPresented: $mounted) {
                GeometryReader { g in
                    let h = g.size.height + g.safeAreaInsets.top + g.safeAreaInsets.bottom
                    ZStack(alignment: .top) {
                        scrim
                            .opacity(up ? max(0, 1 - drag / max(h, 1)) : 0)
                            .ignoresSafeArea()
                        cover()
                            .environment(\.closeCover) { close() }
                            .clipShape(RoundedRectangle(cornerRadius: moving ? Theme.radiusDisplay : 0, style: .continuous))
                            .overlay(alignment: .top) {
                                if grabber {
                                    Capsule().fill(Theme.textTertiary)
                                        .frame(width: Theme.sizeGrabberPage.width, height: Theme.sizeGrabberPage.height)
                                        .padding(.top, Theme.grabberPageY - g.safeAreaInsets.top)
                                        // A 120 × 44 handle around the capsule, not the full
                                        // width: the page's own top-corner buttons (the running
                                        // panel's ‹ and ×, at y 62–106) must still take taps.
                                        .frame(width: 120, alignment: .top)
                                        .frame(minHeight: 44, alignment: .top)
                                        .contentShape(Rectangle())
                                        .gesture(pullDown(h))
                                        .frame(maxWidth: .infinity)
                                        .accessibilityHidden(true)
                                }
                            }
                            .offset(y: up ? drag : h)
                    }
                }
                .presentationBackground(.clear)
                .onAppear {
                    withAnimation(spring.animation) { up = true }
                }
            }
            .onChange(of: isPresented) { _, now in
                if now { present() } else if up { close() }
            }
            .onAppear { if isPresented { present() } }
    }

    private var moving: Bool { rounded && (!up || drag > 0) }

    private func present() {
        guard !mounted else { return }
        var t = Transaction()
        t.disablesAnimations = true
        withTransaction(t) { mounted = true }
    }

    private func close() {
        withAnimation(spring.animation) {
            up = false
            drag = 0
        } completion: {
            var t = Transaction()
            t.disablesAnimations = true
            withTransaction(t) { mounted = false }
            if isPresented { isPresented = false }
            onDismissed?()
        }
    }

    private func pullDown(_ h: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 10)
            .onChanged { v in drag = max(0, v.translation.height) }
            .onEnded { v in
                if drag > 120 || v.predictedEndTranslation.height > 300 {
                    close()
                } else {
                    withAnimation(spring.animation) { drag = 0 }
                }
            }
    }
}
