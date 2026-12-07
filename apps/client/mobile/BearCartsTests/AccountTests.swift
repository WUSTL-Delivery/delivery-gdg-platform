import Foundation
import Testing
@testable import BearCarts

struct PhoneNumberTests {
    @Test(arguments: ["3145550123", "(314) 555-0123", "314.555.0123", "+1 314 555 0123", "1-314-555-0123"])
    func acceptsUSNumbers(_ text: String) {
        #expect(PhoneNumber.national(text) == "3145550123")
    }

    @Test(arguments: ["555-0123", "31455501234", "0145550123", "+44 20 7946 0958", "abc"])
    func rejectsOthers(_ text: String) {
        #expect(PhoneNumber.national(text) == nil)
    }

    @Test func formats() {
        #expect(PhoneNumber.format("3145550123") == "(314) 555-0123")
    }
}

struct ProfileTests {
    @Test func newProfileStartsWithTheGoogleName() {
        let user = AuthUser(id: "1", email: "a@wustl.edu", name: "Ada Bear", photoURL: nil)
        #expect(Profile.new(for: user).orderName == "Ada Bear")
    }

    @Test func checksNameAndPhone() {
        #expect(Profile(orderName: "  ").problem == .noName)
        #expect(Profile(orderName: "Ada", phone: "555").problem == .badPhone)
        #expect(Profile(orderName: "Ada", phone: "").problem == nil)
        #expect(Profile(orderName: "Ada", phone: "314 555 0123").problem == nil)
    }

    @Test func cleansBeforeSaving() {
        let p = Profile(orderName: " Ada ", phone: "+1 314 555 0123").cleaned
        #expect(p.orderName == "Ada")
        #expect(p.phone == "(314) 555-0123")
    }
}

/// Signs in instantly as a fixed user, and remembers whether it's signed in.
final class FakeAuth: AuthService, @unchecked Sendable {
    let user = AuthUser(id: "fake-1", email: "ada.bear@wustl.edu", name: "Ada Bear", photoURL: nil)
    private let lock = NSLock()
    private var _signedIn = false
    var signedIn: Bool { lock.withLock { _signedIn } }

    func restore() async -> AuthUser? { signedIn ? user : nil }
    func signIn() async throws -> AuthUser {
        lock.withLock { _signedIn = true }
        return user
    }
    func signOut() async { lock.withLock { _signedIn = false } }
    func disconnect() async { await signOut() }
}

@MainActor
struct AccountStoreTests {
    private let storage = UserDefaults(suiteName: "AccountStoreTests-\(UUID().uuidString)")!

    @Test func restoresSignedOut() async {
        let store = AccountStore(auth: FakeAuth(), storage: storage)
        #expect(store.phase == .restoring)
        await store.restore()
        #expect(store.phase == .signedOut)
    }

    @Test func signInStartsAProfileFromGoogle() async {
        let store = AccountStore(auth: FakeAuth(), storage: storage)
        await store.signIn()
        #expect(store.phase == .signedIn)
        #expect(store.profile.orderName == "Ada Bear")
        #expect(store.initials == "AB")
    }

    @Test func profileIsKeptAcrossSignIns() async {
        let auth = FakeAuth()
        let store = AccountStore(auth: auth, storage: storage)
        await store.signIn()
        store.save(Profile(orderName: "Ada", phone: "3145550123", usualDropoffID: "olin-library"))
        await store.signOut()
        #expect(store.phase == .signedOut)
        #expect(store.profile == Profile())

        await store.signIn()
        #expect(store.profile.orderName == "Ada")
        #expect(store.profile.phone == "(314) 555-0123")
        #expect(store.profile.usualDropoffID == "olin-library")
    }

    @Test func invalidProfilesAreNotSaved() async {
        let store = AccountStore(auth: FakeAuth(), storage: storage)
        await store.signIn()
        store.save(Profile(orderName: ""))
        #expect(store.profile.orderName == "Ada Bear")
    }

    @Test func deletingForgetsTheProfile() async {
        let auth = FakeAuth()
        let store = AccountStore(auth: auth, storage: storage)
        await store.signIn()
        store.save(Profile(orderName: "Ada"))
        await store.deleteAccount()
        #expect(store.phase == .signedOut)
        #expect(!auth.signedIn)
        await store.signIn()
        #expect(store.profile.orderName == "Ada Bear")
    }
}

@MainActor
struct TripDefaultsTests {
    @Test func defaultsFillAFreshTrip() async {
        let trip = TripStore(router: StraightRouter())
        await trip.load()
        trip.applyDefaults(TripDefaults(name: "Ada", dropoffID: "olin-library"))
        #expect(trip.order.name == "Ada")
        #expect(trip.dropoffID == "olin-library")
    }

    @Test func choicesMadeForThisTripStay() async {
        let trip = TripStore(router: StraightRouter())
        await trip.load()
        trip.applyDefaults(TripDefaults(name: "Ada", dropoffID: "olin-library"))
        trip.order.name = "Sam"
        trip.setPoint(.dropoff, "bauer-hall")
        trip.applyDefaults(TripDefaults(name: "Ada B.", dropoffID: "lopata-hall"))
        #expect(trip.order.name == "Sam")
        #expect(trip.dropoffID == "bauer-hall")
        // A new trip starts from the latest defaults.
        trip.reset()
        #expect(trip.order.name == "Ada B.")
        #expect(trip.dropoffID == "lopata-hall")
    }

    @Test func signOutForgetsEverything() async {
        let trip = TripStore(router: StraightRouter())
        await trip.load()
        trip.applyDefaults(TripDefaults(name: "Ada", dropoffID: "olin-library"))
        trip.setPoint(.pickup, "duc")
        await trip.clearForSignOut()
        #expect(trip.pickupID == nil)
        #expect(trip.dropoffID == nil)
        #expect(trip.order == Order())
    }
}
