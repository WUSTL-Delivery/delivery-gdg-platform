import Testing
@testable import BearCarts

struct SearchTests {
    @Test func nicknameFindsBuilding() async {
        let places = await getKeyNodes()
        #expect(searchKeyNodes(places, "ibbys").first?.id == "duc")
    }

    @Test func accentsAreIgnored() async {
        let places = await getKeyNodes()
        let hits = searchKeyNodes(places, "cafe bergson")
        #expect(hits.first?.id == "duc")
    }

    @Test func emptyQueryListsEverythingAToZ() async {
        let places = await getKeyNodes()
        #expect(places.count == 11)
        #expect(searchKeyNodes(places, "  ").map(\.id) == places.map(\.id))
        #expect(places.first?.key.name == "Anheuser-Busch Hall")
    }

    @Test func nameMatchesOutrankAliases() async {
        let places = await getKeyNodes()
        // "Olin Library" by name beats "olin business" (an alias of Bauer Hall).
        #expect(searchKeyNodes(places, "olin").first?.id == "olin-library")
    }
}

struct TripTests {
    @Test(arguments: [("#48213", "48213"), ("48213", "48213"), ("  # 48213 ", "48213")])
    func orderNumbers(input: String, expected: String) {
        #expect(cleanOrderNumber(input) == expected)
    }

    @Test func distances() {
        #expect(formatDistance(50) == "160 ft")
        #expect(formatDistance(1609.34) == "1.0 mi")
        #expect(rideMinutes(0) == 1)
        #expect(rideMinutes(cartSpeedMPS * 600) == 10)
    }

    @Test func arcRunsEndToEnd() {
        let a = LngLat(-90.31, 38.647)
        let b = LngLat(-90.305, 38.649)
        let arc = routeArc(a, b)
        #expect(arc.count == 49)
        #expect(distanceMeters(arc.first!, a) < 0.01)
        #expect(distanceMeters(arc.last!, b) < 0.01)
    }
}

struct GeoTests {
    let path: GeoPath = [LngLat(-90.31, 38.647), LngLat(-90.31, 38.648), LngLat(-90.309, 38.648)]

    @Test func pointAlongClampsAndFindsSegments() {
        let total = pathMeters(path)
        #expect(pointAlong(path, -5).lngLat == path[0])
        let end = pointAlong(path, total + 100)
        #expect(abs(end.lng - path[2].lng) < 1e-9 && abs(end.lat - path[2].lat) < 1e-9)
        // First leg runs north, second east.
        #expect(abs(pointAlong(path, 10).heading) < 1)
        #expect(abs(pointAlong(path, total - 1).heading - 90) < 1)
    }

    @Test func remainingPathStartsWhereYouAre() {
        let first = distanceMeters(path[0], path[1])
        let rest = remainingPath(path, first + 5)
        #expect(rest.count == 2)
        #expect(rest.last == path[2])
        #expect(abs(pathMeters(rest) - (pathMeters(path) - first - 5)) < 0.5)
    }
}

/// Answers instantly with a straight line, so the mock doesn't touch the network.
struct StraightRouter: Router {
    func route(from a: LngLat, to b: LngLat) async -> Route {
        Route(path: [a, b], meters: distanceMeters(a, b), source: .estimate)
    }
}

struct MockDeliveryTests {
    private let request = CartRequest(
        pickup: .init(id: "duc", lng: -90.31048, lat: 38.64778),
        dropoff: .init(id: "olin-library", lng: -90.30773, lat: 38.64858),
        order: .init(number: "48213", name: "Sam")
    )

    @Test(.timeLimit(.minutes(1)))
    func runsThroughEveryStatusInOrder() async throws {
        let service = MockDeliveryService(speedup: 2000, router: StraightRouter())
        let id = try await service.request(request)
        var seen: [DeliveryStatus] = []
        var last = DeliveryUpdate()
        for await update in await service.updates(for: id) {
            if seen.last != update.status { seen.append(update.status) }
            last = update
            if update.status == .arrived { break }
        }
        #expect(seen == [.assigning, .toPickup, .loading, .toDropoff, .arrived])
        #expect(last.robot != nil)
        #expect(last.qrCode?.hasPrefix("bearcarts:\(id):") == true)
        #expect(last.dropoffEtaSeconds == nil)
    }

    @Test(.timeLimit(.minutes(1)))
    func cancelStopsTheDelivery() async throws {
        let service = MockDeliveryService(speedup: 1, router: StraightRouter())
        let id = try await service.request(request)
        await service.cancel(id)
        for await update in await service.updates(for: id) {
            #expect(update.status == .cancelled)
            break
        }
    }
}
