import MapKit
import SwiftUI

/// The welcome screen: the campus behind glass, and a way in with Google.
struct SignInView: View {
    @Environment(AccountStore.self) private var account

    var body: some View {
        ZStack(alignment: .bottom) {
            // The campus as a still backdrop, fading into the page.
            // Tilted, the camera looks north from its centre, so aim it at the South 40 to show the main campus.
            Map(initialPosition: .camera(MapCamera(centerCoordinate: LngLat(-90.3095, 38.6430).coordinate, distance: 1500, heading: 0, pitch: 60)),
                interactionModes: [])
                .mapStyle(.standard(elevation: .realistic, emphasis: .muted, pointsOfInterest: .excludingAll))
                .mapControls {}
                .allowsHitTesting(false)
                .accessibilityHidden(true)
                .overlay {
                    LinearGradient(stops: [.init(color: .wash.opacity(0), location: 0.15), .init(color: .wash, location: 0.62)],
                                   startPoint: .top, endPoint: .bottom)
                }
                .ignoresSafeArea()

            VStack(spacing: 28) {
                VStack(spacing: 12) {
                    Logo(size: 64)
                    Text("BearCarts")
                        .font(.largeTitle.weight(.heavy))
                        .foregroundStyle(Color.ink)
                    Text("Food from any dining spot on campus, brought to you by cart.")
                        .font(.title3)
                        .foregroundStyle(Color.inkSoft)
                        .multilineTextAlignment(.center)
                }
                .accessibilityElement(children: .combine)

                VStack(spacing: 12) {
                    Button {
                        Task { await account.signIn() }
                    } label: {
                        HStack(spacing: 10) {
                            if account.signingIn {
                                ProgressView().tint(.white)
                            } else {
                                Image(systemName: "person.crop.circle.fill")
                            }
                            Text(account.signingIn ? "Signing in…" : "Continue with Google")
                        }
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.glassProminent)
                    .tint(.brandRed)
                    .controlSize(.extraLarge)
                    .disabled(account.signingIn)

                    if let error = account.signInError {
                        Label(error, systemImage: "exclamationmark.circle.fill")
                            .font(.footnote)
                            .foregroundStyle(Color.brandRed)
                    }

                    Text("Use your WashU Google account.")
                        .font(.footnote)
                        .foregroundStyle(Color.inkSoft)
                    // Remove once Google Sign-In is wired up.
                    Text("Sign-in is simulated in this build.")
                        .font(.caption)
                        .foregroundStyle(Color.inkFaint)
                }
            }
            .padding(.horizontal, 28)
            .padding(.bottom, 24)
        }
        .background(Color.wash)
    }
}

/// Shown for a moment at launch while a previous sign-in is restored.
struct LaunchView: View {
    var body: some View {
        Logo(size: 64)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.wash)
    }
}
