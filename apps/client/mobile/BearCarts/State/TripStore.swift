import Foundation
import Observation

enum Field: Sendable {
    case pickup
    case dropoff

    var other: Field { self == .pickup ? .dropoff : .pickup }
}

/// What the cart needs to collect the right food. More fields come with the full spec.
struct Order: Equatable, Sendable {
    var number = ""
    var name = ""
}

/// What a new trip starts with. Comes from the account's profile.
struct TripDefaults: Equatable, Sendable {
    /// The name orders are under.
    var name = ""
    /// The usual drop-off, if the person has one.
    var dropoffID: String?
}

/// Which step of a trip the sheet is showing.
enum SheetMode: Equatable {
    case plan, search, review, tracking
}

/// Trip state: pickup, drop-off, search, order, and the live delivery. Ported from useTripStore.ts.
@Observable
@MainActor
final class TripStore {
    /// Pickable key nodes, A→Z.
    private(set) var places: [KeyNodeEntry] = []
    private(set) var pickupID: String?
    private(set) var dropoffID: String?
    /// Field being typed into. The sheet expands into search while this is set.
    private(set) var editing: Field?
    var query = ""
    /// Pin whose place card is open.
    private(set) var inspectID: String?
    var order = Order()
    /// Waiting on the service to accept a request.
    private(set) var requesting = false
    private(set) var requestError: String?
    /// The live delivery once a cart's been requested.
    private(set) var delivery: (id: String, update: DeliveryUpdate)?
    /// The route for the current pickup and drop-off: an estimate straight away, then the real one when it lands.
    private(set) var route: Route?

    /// What a new trip starts with, from the account's profile.
    private(set) var defaults = TripDefaults()
    private let api: any DeliveryAPI
    private let router: any Router
    private var tracking: Task<Void, Never>?
    private var routing: Task<Void, Never>?

    init(api: any DeliveryAPI = MockDeliveryService.shared, router: any Router = WalkingRouter.shared) {
        self.api = api
        self.router = router
    }

    // MARK: Derived

    var pickup: KeyNodeEntry? { place(pickupID) }
    var dropoff: KeyNodeEntry? { place(dropoffID) }
    var inspected: KeyNodeEntry? { place(inspectID) }

    func place(_ id: String?) -> KeyNodeEntry? { places.first { $0.id == id } }

    var mode: SheetMode {
        if delivery != nil, pickup != nil, dropoff != nil { return .tracking }
        if editing != nil { return .search }
        if pickup != nil, dropoff != nil { return .review }
        return .plan
    }

    /// Search results for the field being edited. Pickups have to be somewhere with food.
    var results: [KeyNodeEntry] {
        let pool = editing == .pickup ? places.filter { $0.key.kind == .food } : places
        return searchKeyNodes(pool, query)
    }

    // MARK: Actions

    func load() async {
        places = await getKeyNodes()
    }

    /// Set one end of the trip. Picking the other end's place clears that end.
    func setPoint(_ field: Field, _ id: String?) {
        if field == .pickup {
            pickupID = id
            if id != nil, dropoffID == id { dropoffID = nil }
        } else {
            dropoffID = id
            if id != nil, pickupID == id { pickupID = nil }
        }
        inspectID = nil
        refreshRoute()
    }

    /// Pick a search result for the field being edited, then move on to the next empty field.
    func choose(_ id: String) {
        guard let field = editing else { return }
        setPoint(field, id)
        let next = field.other
        editing = (next == .pickup ? pickupID : dropoffID) == nil ? next : nil
        query = ""
    }

    func startEditing(_ field: Field) {
        editing = field
        query = ""
        inspectID = nil
    }

    func stopEditing() {
        editing = nil
        query = ""
    }

    func swap() {
        (pickupID, dropoffID) = (dropoffID, pickupID)
        refreshRoute()
    }

    func inspect(_ id: String?) {
        inspectID = id
    }

    func request() async {
        guard let pickup, let dropoff, !requesting else { return }
        requesting = true
        requestError = nil
        inspectID = nil
        defer { requesting = false }
        do {
            let id = try await api.request(CartRequest(
                pickup: .init(id: pickup.id, lng: pickup.lng, lat: pickup.lat),
                dropoff: .init(id: dropoff.id, lng: dropoff.lng, lat: dropoff.lat),
                order: .init(number: cleanOrderNumber(order.number), name: order.name.trimmingCharacters(in: .whitespaces))
            ))
            track(id)
        } catch {
            print(error)
            requestError = "The cart service didn’t answer. Try again in a moment."
        }
    }

    /// Cancel the delivery and go back to the trip as it was.
    func cancel() async {
        guard let delivery else { return }
        await api.cancel(delivery.id)
        stopTracking()
        self.delivery = nil
    }

    /// Clear everything for the next trip. It starts again from the profile's name and usual drop-off.
    func reset() {
        stopTracking()
        routing?.cancel()
        pickupID = nil
        dropoffID = defaults.dropoffID
        editing = nil
        query = ""
        inspectID = nil
        order = Order(name: defaults.name)
        requestError = nil
        delivery = nil
        route = nil
    }

    /// Take new defaults from the profile, and apply them to the trip in progress where it still has the old ones.
    /// A name or drop-off the person changed for this trip stays as they set it.
    func applyDefaults(_ new: TripDefaults) {
        let old = defaults
        defaults = new
        if order.name.isEmpty || order.name == old.name { order.name = new.name }
        if delivery == nil, dropoffID == old.dropoffID, new.dropoffID == nil || new.dropoffID != pickupID {
            dropoffID = new.dropoffID
            refreshRoute()
        }
    }

    /// Sign-out: stop any live request and forget the trip and its defaults.
    func clearForSignOut() async {
        if let status = delivery?.update.status, status != .arrived, status != .cancelled { await cancel() }
        defaults = TripDefaults()
        reset()
    }

    // MARK: Internals

    private func track(_ id: String) {
        stopTracking()
        tracking = Task { [api] in
            for await update in await api.updates(for: id) {
                guard !Task.isCancelled else { break }
                self.delivery = (id, update)
            }
        }
    }

    private func stopTracking() {
        tracking?.cancel()
        tracking = nil
    }

    private func refreshRoute() {
        routing?.cancel()
        guard let a = pickup?.lngLat, let b = dropoff?.lngLat else {
            route = nil
            return
        }
        route = WalkingRouter.shared.cached(from: a, to: b) ?? estimateRoute(a, b)
        guard route?.source == .estimate else { return }
        routing = Task { [router] in
            let fetched = await router.route(from: a, to: b)
            // Never let a route outlive the trip it belongs to.
            guard !Task.isCancelled, self.pickup?.lngLat == a, self.dropoff?.lngLat == b else { return }
            self.route = fetched
        }
    }
}

extension TripStore {
    /// For demos and testing: the `-demo review` launch argument fills in a trip from the DUC to Olin Library,
    /// and `-demo track` requests a cart for it too.
    func runDemo(_ step: String?) async {
        guard let step, ["review", "track"].contains(step) else { return }
        setPoint(.pickup, "duc")
        setPoint(.dropoff, "olin-library")
        order.number = "#48213"
        if order.name.isEmpty { order.name = "Sam" }
        if step == "track" { await request() }
    }
}
