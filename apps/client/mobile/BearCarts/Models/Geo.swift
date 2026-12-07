import CoreLocation

/// A point on the map. Mirrors the web app's `[lng, lat]` pairs.
struct LngLat: Hashable, Sendable {
    var lng: Double
    var lat: Double

    init(_ lng: Double, _ lat: Double) {
        self.lng = lng
        self.lat = lat
    }

    init(_ c: CLLocationCoordinate2D) {
        self.init(c.longitude, c.latitude)
    }

    var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: lat, longitude: lng) }
}

typealias GeoPath = [LngLat]

private let rad = Double.pi / 180

func distanceMeters(_ a: LngLat, _ b: LngLat) -> Double {
    let r = 6_371_000.0
    let dLat = (b.lat - a.lat) * rad
    let dLng = (b.lng - a.lng) * rad
    let h = pow(sin(dLat / 2), 2) + cos(a.lat * rad) * cos(b.lat * rad) * pow(sin(dLng / 2), 2)
    return 2 * r * asin(sqrt(h))
}

/// Compass bearing from a to b, degrees clockwise from north.
func bearing(_ a: LngLat, _ b: LngLat) -> Double {
    let y = sin((b.lng - a.lng) * rad) * cos(b.lat * rad)
    let x = cos(a.lat * rad) * sin(b.lat * rad) - sin(a.lat * rad) * cos(b.lat * rad) * cos((b.lng - a.lng) * rad)
    return (atan2(y, x) / rad + 360).truncatingRemainder(dividingBy: 360)
}

/// Distance from the start of the path to each vertex.
func cumulativeMeters(_ path: GeoPath) -> [Double] {
    guard !path.isEmpty else { return [] }
    var out = [0.0]
    for i in 1..<path.count { out.append(out[i - 1] + distanceMeters(path[i - 1], path[i])) }
    return out
}

func pathMeters(_ path: GeoPath) -> Double { cumulativeMeters(path).last ?? 0 }

struct PathPoint: Equatable {
    var lng: Double
    var lat: Double
    var heading: Double
    /// Index of the vertex this point is heading toward.
    var next: Int

    var lngLat: LngLat { LngLat(lng, lat) }
}

/// Where you are, and which way you face, after travelling `meters` along the path.
func pointAlong(_ path: GeoPath, _ meters: Double, cum: [Double]? = nil) -> PathPoint {
    let cum = cum ?? cumulativeMeters(path)
    guard let first = path.first else { return PathPoint(lng: 0, lat: 0, heading: 0, next: 0) }
    guard path.count > 1 else { return PathPoint(lng: first.lng, lat: first.lat, heading: 0, next: 0) }
    let total = cum.last ?? 0
    let d = min(max(meters, 0), total)
    var i = 1
    while i < path.count - 1 && cum[i] < d { i += 1 }
    let a = path[i - 1]
    let b = path[i]
    let seg = cum[i] - cum[i - 1]
    let t = min(1, (d - cum[i - 1]) / (seg == 0 ? 1 : seg))
    return PathPoint(lng: a.lng + (b.lng - a.lng) * t, lat: a.lat + (b.lat - a.lat) * t, heading: bearing(a, b), next: i)
}

/// The part of the path still ahead after travelling `meters`.
func remainingPath(_ path: GeoPath, _ meters: Double) -> GeoPath {
    guard path.count >= 2 else { return path }
    let here = pointAlong(path, meters)
    return [here.lngLat] + path[here.next...]
}
