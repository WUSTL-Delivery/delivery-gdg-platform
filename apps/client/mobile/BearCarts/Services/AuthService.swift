import Foundation

/// Who's signed in, as the identity provider (Google) reports it.
struct AuthUser: Codable, Equatable, Sendable {
    /// The provider's stable account ID (Google's `sub`). Profiles are stored under it.
    var id: String
    var email: String
    /// The name on the Google account. The profile's name for orders starts from this.
    var name: String
    var photoURL: URL?
}

/// The one place sign-in comes from. Google Sign-In plugs in here: `AccountStore` and every screen
/// only talk to this protocol.
///
/// A Google version would:
/// - `restore()`: `GIDSignIn.sharedInstance.restorePreviousSignIn()`
/// - `signIn()`: `GIDSignIn.sharedInstance.signIn(withPresenting:hint:additionalScopes:)`, then check the
///   `hd` claim is wustl.edu and hand the ID token to the backend
/// - `signOut()`: `GIDSignIn.sharedInstance.signOut()`
/// - `disconnect()`: `GIDSignIn.sharedInstance.disconnect()`, to revoke access when the account is deleted
protocol AuthService: Sendable {
    /// The account signed in last time, if it's still valid.
    func restore() async -> AuthUser?
    func signIn() async throws -> AuthUser
    func signOut() async
    /// Signs out and revokes this app's access to the account.
    func disconnect() async
}

/// Stand-in for Google Sign-In until it's wired up: "signs in" as a sample WashU student and remembers it.
///
/// The `-auth signedIn` / `-auth signedOut` launch arguments force either state, for demos and UI tests.
/// `-demo` implies signed in.
struct PlaceholderAuthService: AuthService {
    static let sampleUser = AuthUser(id: "placeholder-0001", email: "alex.bear@wustl.edu", name: "Alex Bear", photoURL: nil)
    private static let signedInKey = "auth.placeholder.signedIn"

    func restore() async -> AuthUser? {
        let defaults = UserDefaults.standard
        switch defaults.string(forKey: "auth") {
        case "signedIn": return Self.sampleUser
        case "signedOut":
            defaults.removeObject(forKey: Self.signedInKey)
            return nil
        default:
            if defaults.string(forKey: "demo") != nil { return Self.sampleUser }
            return defaults.bool(forKey: Self.signedInKey) ? Self.sampleUser : nil
        }
    }

    func signIn() async throws -> AuthUser {
        // Roughly how long the Google sheet takes to come and go.
        try await Task.sleep(for: .milliseconds(700))
        UserDefaults.standard.set(true, forKey: Self.signedInKey)
        return Self.sampleUser
    }

    func signOut() async {
        UserDefaults.standard.removeObject(forKey: Self.signedInKey)
    }

    func disconnect() async {
        await signOut()
    }
}
