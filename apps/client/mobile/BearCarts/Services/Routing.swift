import MapKit

struct Route: Equatable, Sendable {
    enum Source: Sendable { case walking, estimate }

    var path: GeoPath
    var meters: Double
    /// `.walking` follows real footpaths; `.estimate` is the placeholder arc.
    var source: Source
}

/// The one place routes come from. The team's own router plugs in here: the preview line,
/// the ride time and the mock cart all go through `route(from:to:)`.
protocol Router: Sendable {
    /// Never fails: falls back to an estimate if the router can't be reached.
    func route(from a: LngLat, to b: LngLat) async -> Route
}

func estimateRoute(_ a: LngLat, _ b: LngLat) -> Route {
    Route(path: routeArc(a, b), meters: distanceMeters(a, b) * detour, source: .estimate)
}

/// Stand-in for the team's router: Apple Maps walking directions, which follow campus footpaths.
@MainActor
final class WalkingRouter: Router {
    static let shared = WalkingRouter()

    private var pending: [String: Task<Route, Never>] = [:]
    private(set) var resolved: [String: Route] = [:]

    private static func key(_ a: LngLat, _ b: LngLat) -> String {
        String(format: "%.5f,%.5f;%.5f,%.5f", a.lng, a.lat, b.lng, b.lat)
    }

    /// A route already fetched for this pair, if any. Lets the UI skip the estimate on repeat trips.
    func cached(from a: LngLat, to b: LngLat) -> Route? { resolved[Self.key(a, b)] }

    nonisolated func route(from a: LngLat, to b: LngLat) async -> Route {
        await routeOnMain(a, b)
    }

    private func routeOnMain(_ a: LngLat, _ b: LngLat) async -> Route {
        let k = Self.key(a, b)
        if let route = resolved[k] { return route }
        if let task = pending[k] { return await task.value }
        let task = Task<Route, Never> {
            do {
                let route = try await Self.fetch(a, b)
                resolved[k] = route
                return route
            } catch {
                print("Routing failed, showing an estimate instead.", error)
                pending[k] = nil // try again next time
                return estimateRoute(a, b)
            }
        }
        pending[k] = task
        return await task.value
    }

    private static func fetch(_ a: LngLat, _ b: LngLat) async throws -> Route {
        let request = MKDirections.Request()
        request.source = MKMapItem(location: CLLocation(latitude: a.lat, longitude: a.lng), address: nil)
        request.destination = MKMapItem(location: CLLocation(latitude: b.lat, longitude: b.lng), address: nil)
        request.transportType = .walking
        let directions = MKDirections(request: request)
        // Give up after 8 seconds, like the web app does.
        let timeout = Task { @MainActor in
            try await Task.sleep(for: .seconds(8))
            directions.cancel()
        }
        defer { timeout.cancel() }

        let response = try await directions.calculate()
        guard let polyline = response.routes.first?.polyline, polyline.pointCount >= 2 else {
            throw URLError(.cannotParseResponse)
        }
        var coords = [CLLocationCoordinate2D](repeating: kCLLocationCoordinate2DInvalid, count: polyline.pointCount)
        polyline.getCoordinates(&coords, range: NSRange(location: 0, length: polyline.pointCount))
        // Directions snap both ends onto the nearest path; join them back to the actual pins.
        let full: GeoPath = [a] + coords.map(LngLat.init) + [b]
        return Route(path: full, meters: pathMeters(full), source: .walking)
    }
}
