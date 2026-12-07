import Foundation

// The contract between the app and the cart service. Everything the UI knows
// about a delivery arrives through `updates(for:)`, the way a websocket or
// server-sent events feed would deliver it. MockDeliveryService implements it
// today; a real client implements the same protocol.

enum DeliveryStatus: String, Sendable {
    /// Request received; the service is choosing which cart to send.
    case assigning
    /// A cart is driving to the pickup.
    case toPickup = "to_pickup"
    /// The cart is at the pickup, being loaded.
    case loading
    /// Food is aboard and on its way to the drop-off.
    case toDropoff = "to_dropoff"
    case arrived
    case cancelled
}

struct Robot: Equatable, Sendable {
    var id: String
    var name: String
}

/// A GPS reading from the cart.
struct RobotFix: Equatable, Sendable {
    var lng: Double
    var lat: Double
    /// Degrees clockwise from north.
    var heading: Double
    /// When the cart took the reading.
    var at: Date
}

struct DeliveryLegs: Equatable, Sendable {
    var toPickup: GeoPath
    var toDropoff: GeoPath
}

struct DeliveryUpdate: Equatable, Sendable {
    var status: DeliveryStatus = .assigning
    var robot: Robot?
    var fix: RobotFix?
    /// The path the cart will drive for each leg, as planned by the service.
    var legs: DeliveryLegs?
    /// Metres driven along the current leg (toPickup or toDropoff, by status).
    var progress: Double = 0
    /// Seconds until the cart reaches the pickup. Nil once it's there.
    var pickupEtaSeconds: Double?
    /// Seconds until the food reaches the drop-off. Nil while a cart is being chosen and once it's arrived.
    var dropoffEtaSeconds: Double?
    /// The text inside the handoff QR code, which the cart scans to finish the delivery.
    /// The service sends the text and the app draws the code. Nil until the service issues one.
    var qrCode: String?
}

struct CartRequest: Sendable {
    struct Stop: Sendable {
        var id: String
        var lng: Double
        var lat: Double
    }

    struct Order: Sendable {
        var number: String
        var name: String
    }

    var pickup: Stop
    var dropoff: Stop
    var order: Order
}

protocol DeliveryAPI: Sendable {
    /// Returns the delivery's ID.
    func request(_ req: CartRequest) async throws -> String
    /// Yields the current state straight away, then every change. Ends when the caller stops listening.
    func updates(for deliveryID: String) async -> AsyncStream<DeliveryUpdate>
    func cancel(_ deliveryID: String) async
}
