import Foundation
import Observation

/// Who's signed in, and their profile. Profiles are kept on the device, one per account, until the
/// backend has somewhere to keep them.
@Observable
@MainActor
final class AccountStore {
    enum Phase: Equatable {
        /// Checking for a previous sign-in at launch.
        case restoring
        case signedOut
        case signedIn
    }

    private(set) var phase = Phase.restoring
    private(set) var user: AuthUser?
    private(set) var profile = Profile()
    private(set) var signingIn = false
    private(set) var signInError: String?
    /// The Account page is open.
    var showingAccount = false

    private let auth: any AuthService
    private let storage: UserDefaults

    init(auth: any AuthService = PlaceholderAuthService(), storage: UserDefaults = .standard) {
        self.auth = auth
        self.storage = storage
    }

    /// The name to show for the person: their name for orders, or Google's if that's blank.
    var displayName: String {
        let name = profile.orderName.trimmingCharacters(in: .whitespaces)
        return name.isEmpty ? (user?.name ?? "") : name
    }

    var initials: String {
        let words = displayName.split(separator: " ")
        let letters = [words.first, words.count > 1 ? words.last : nil].compactMap { $0?.first }
        return letters.isEmpty ? "?" : String(letters).uppercased()
    }

    // MARK: Actions

    func restore() async {
        if let user = await auth.restore() {
            signedIn(user)
        } else {
            phase = .signedOut
        }
    }

    func signIn() async {
        guard !signingIn else { return }
        signingIn = true
        signInError = nil
        defer { signingIn = false }
        do {
            signedIn(try await auth.signIn())
        } catch is CancellationError {
            // They closed the sign-in sheet. Nothing to say.
        } catch {
            print(error)
            signInError = "Couldn’t sign in with Google. Check your connection and try again."
        }
    }

    func signOut() async {
        await auth.signOut()
        signedOut()
    }

    /// Deletes this account's profile from the device and revokes the app's access to the Google account.
    /// Once there's a backend, this is also where it's asked to delete the account's data.
    func deleteAccount() async {
        if let user { storage.removeObject(forKey: Self.profileKey(user.id)) }
        await auth.disconnect()
        signedOut()
    }

    func save(_ profile: Profile) {
        guard let user, profile.problem == nil else { return }
        let cleaned = profile.cleaned
        self.profile = cleaned
        if let data = try? JSONEncoder().encode(cleaned) { storage.set(data, forKey: Self.profileKey(user.id)) }
    }

    // MARK: Internals

    private static func profileKey(_ userID: String) -> String { "profile.\(userID)" }

    private func signedIn(_ user: AuthUser) {
        self.user = user
        let saved = storage.data(forKey: Self.profileKey(user.id)).flatMap { try? JSONDecoder().decode(Profile.self, from: $0) }
        profile = saved ?? .new(for: user)
        signInError = nil
        phase = .signedIn
    }

    private func signedOut() {
        user = nil
        profile = Profile()
        showingAccount = false
        phase = .signedOut
    }
}
