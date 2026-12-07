import Foundation
import Security

/// A pretend cart service. It picks the nearest free cart, plans both legs
/// along walking paths, then drives the cart along them and streams GPS fixes,
/// just like the real service will.
///
/// Time runs faster than real life so a demo doesn't take ten minutes. ETAs are
/// still reported in real-world seconds, as the real service would. Change the
/// speed with the `-sim <factor>` launch argument (default 10, 1 = real time).
actor MockDeliveryService: DeliveryAPI {
    @MainActor static let shared = MockDeliveryService(
        speedup: UserDefaults.standard.double(forKey: "sim").nonZero ?? 10,
        router: WalkingRouter.shared
    )

    /// How often the cart reports its position, in real (wall-clock) seconds.
    private let fixInterval: Duration = .milliseconds(500)
    /// Simulated seconds for each step that isn't driving.
    private let assignSeconds = 20.0
    private let loadingSeconds = 45.0

    private struct FleetCart {
        var robot: Robot
        /// Where the cart waits when it's free.
        var home: LngLat
        var busy = false
    }

    private struct Delivery {
        var update = DeliveryUpdate()
        var listeners: [UUID: AsyncStream<DeliveryUpdate>.Continuation] = [:]
        var task: Task<Void, Never>?
        var cart: Int?
    }

    private let speedup: Double
    private let router: any Router
    private var fleet: [FleetCart] = [
        FleetCart(robot: Robot(id: "bc-03", name: "BearCart 03"), home: LngLat(-90.31377, 38.64494)), // South 40, by Umrath House
        FleetCart(robot: Robot(id: "bc-07", name: "BearCart 07"), home: LngLat(-90.3051, 38.64803)), // Brookings Quad
        FleetCart(robot: Robot(id: "bc-12", name: "BearCart 12"), home: LngLat(-90.3148, 38.64922)), // by Sumers Rec Center
    ]
    private var deliveries: [String: Delivery] = [:]

    init(speedup: Double, router: any Router) {
        self.speedup = speedup
        self.router = router
    }

    // MARK: DeliveryAPI

    func request(_ req: CartRequest) async throws -> String {
        let id = "dlv_\(String(Int(Date.now.timeIntervalSince1970 * 1000), radix: 36))_\(deliveries.count)"
        deliveries[id] = Delivery()
        deliveries[id]?.task = Task { await self.run(id, req) }
        return id
    }

    func updates(for deliveryID: String) async -> AsyncStream<DeliveryUpdate> {
        let (stream, continuation) = AsyncStream.makeStream(of: DeliveryUpdate.self, bufferingPolicy: .bufferingNewest(1))
        guard let d = deliveries[deliveryID] else {
            continuation.finish()
            return stream
        }
        let token = UUID()
        deliveries[deliveryID]?.listeners[token] = continuation
        continuation.onTermination = { _ in
            Task { await self.removeListener(deliveryID, token) }
        }
        continuation.yield(d.update)
        return stream
    }

    func cancel(_ deliveryID: String) async {
        guard let d = deliveries[deliveryID], live(deliveryID) else { return }
        d.task?.cancel()
        if let c = d.cart {
            fleet[c].busy = false
            // It stops wherever it was.
            if let fix = d.update.fix { fleet[c].home = LngLat(fix.lng, fix.lat) }
        }
        emit(deliveryID) {
            $0.status = .cancelled
            $0.pickupEtaSeconds = nil
            $0.dropoffEtaSeconds = nil
        }
    }

    // MARK: Simulation

    private func removeListener(_ id: String, _ token: UUID) {
        deliveries[id]?.listeners[token] = nil
    }

    private func live(_ id: String) -> Bool {
        deliveries[id].map { $0.update.status != .cancelled } ?? false
    }

    private func emit(_ id: String, _ change: (inout DeliveryUpdate) -> Void) {
        guard var d = deliveries[id] else { return }
        change(&d.update)
        deliveries[id] = d
        for continuation in d.listeners.values { continuation.yield(d.update) }
    }

    /// Waits for simulated seconds. Returns false if the delivery was cancelled meanwhile.
    private func wait(_ id: String, _ simSeconds: Double) async -> Bool {
        try? await Task.sleep(for: .seconds(simSeconds / speedup))
        return !Task.isCancelled && live(id)
    }

    private func run(_ id: String, _ req: CartRequest) async {
        guard await wait(id, assignSeconds) else { return }

        let pickup = LngLat(req.pickup.lng, req.pickup.lat)
        let dropoff = LngLat(req.dropoff.lng, req.dropoff.lat)
        let free = fleet.indices.filter { !fleet[$0].busy }
        let pool = free.isEmpty ? Array(fleet.indices) : free
        let c = pool.min { distanceMeters(fleet[$0].home, pickup) < distanceMeters(fleet[$1].home, pickup) }!
        fleet[c].busy = true
        deliveries[id]?.cart = c

        async let toPickupRoute = router.route(from: fleet[c].home, to: pickup)
        async let toDropoffRoute = router.route(from: pickup, to: dropoff)
        let (toPickup, toDropoff) = await (toPickupRoute, toDropoffRoute)
        guard live(id), !Task.isCancelled else { return }
        emit(id) {
            $0.robot = self.fleet[c].robot
            $0.qrCode = Self.handoffToken(id)
            $0.legs = DeliveryLegs(toPickup: toPickup.path, toDropoff: toDropoff.path)
        }

        let leg2Seconds = toDropoff.meters / cartSpeedMPS
        guard await drive(id, toPickup.path, .toPickup, after: loadingSeconds + leg2Seconds) else { return }

        emit(id) {
            $0.status = .loading
            $0.progress = 0
            $0.pickupEtaSeconds = nil
            $0.dropoffEtaSeconds = self.loadingSeconds + leg2Seconds
        }
        guard await wait(id, loadingSeconds) else { return }

        guard await drive(id, toDropoff.path, .toDropoff, after: 0) else { return }

        emit(id) {
            $0.status = .arrived
            $0.dropoffEtaSeconds = nil
        }
        // The cart waits at the drop-off while the food is collected, then heads home (off-screen).
        fleet[c].busy = false
        fleet[c].home = dropoff
    }

    /// Drive along a path, reporting fixes, until the end. `after` is driving time still to come on later legs.
    /// Returns false if the delivery was cancelled on the way.
    private func drive(_ id: String, _ path: GeoPath, _ status: DeliveryStatus, after: Double) async -> Bool {
        let cum = cumulativeMeters(path)
        let total = cum.last ?? 0
        let start = ContinuousClock.now
        while true {
            guard live(id), !Task.isCancelled else { return false }
            let elapsed = (ContinuousClock.now - start) / .seconds(1)
            let driven = min(total, elapsed * speedup * cartSpeedMPS)
            let here = pointAlong(path, driven, cum: cum)
            let left = (total - driven) / cartSpeedMPS
            emit(id) {
                $0.status = status
                $0.progress = driven
                $0.fix = RobotFix(lng: here.lng, lat: here.lat, heading: here.heading, at: .now)
                $0.pickupEtaSeconds = status == .toPickup ? left : nil
                $0.dropoffEtaSeconds = left + after
            }
            if driven >= total { return true }
            try? await Task.sleep(for: fixInterval)
        }
    }

    /// Stands in for the service's signed handoff token.
    private static func handoffToken(_ deliveryID: String) -> String {
        var bytes = [UInt8](repeating: 0, count: 8)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return "bearcarts:\(deliveryID):\(bytes.map { String(format: "%02x", $0) }.joined())"
    }
}

private extension Double {
    var nonZero: Double? { self == 0 ? nil : self }
}
