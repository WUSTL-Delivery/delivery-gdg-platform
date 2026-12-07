import SwiftUI
import UIKit

@main
struct BearCartsApp: App {
    @State private var account = AccountStore()
    @State private var store = TripStore()

    init() {
        // The standard ⓧ to clear a field while typing in it.
        UITextField.appearance().clearButtonMode = .whileEditing
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(account)
                .environment(store)
        }
    }
}

/// Welcome screen until someone's signed in, then the map.
struct RootView: View {
    @Environment(AccountStore.self) private var account
    @Environment(TripStore.self) private var store

    var body: some View {
        Group {
            switch account.phase {
            case .restoring: LaunchView()
            case .signedOut: SignInView()
            case .signedIn: ContentView()
            }
        }
        .animation(.smooth(duration: 0.4), value: account.phase)
        .task {
            await store.load()
            await account.restore()
        }
        // The profile's name and usual drop-off fill in each trip.
        .onChange(of: account.profile.tripDefaults, initial: true) { _, defaults in
            store.applyDefaults(defaults)
        }
        .onChange(of: account.phase) { _, phase in
            guard phase == .signedIn else { return }
            Task { await store.runDemo(UserDefaults.standard.string(forKey: "demo")) }
        }
    }
}
