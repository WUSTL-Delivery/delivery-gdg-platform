import Foundation

/// A cart rolls at about walking-to-jogging pace (~6 km/h).
let cartSpeedMPS = 1.6
/// Footpaths aren't straight lines. Only used where there's no real route yet.
let detour = 1.35

func rideMinutes(_ meters: Double) -> Int { max(1, Int((meters / cartSpeedMPS / 60).rounded())) }

/// Rough trip size from straight-line distance, for lists where fetching every route would be wasteful.
func tripEstimate(_ a: LngLat, _ b: LngLat) -> (meters: Double, minutes: Int) {
    let meters = distanceMeters(a, b) * detour
    return (meters, rideMinutes(meters))
}

func formatDistance(_ meters: Double) -> String {
    let miles = meters / 1609.34
    if miles < 0.1 { return "\(Int((meters * 3.281 / 10).rounded()) * 10) ft" }
    return String(format: "%.1f mi", miles)
}

/// The time of day `seconds` from now, like "4:05 PM".
func clock(_ secondsFromNow: Double) -> String {
    Date.now.addingTimeInterval(secondsFromNow).formatted(date: .omitted, time: .shortened)
}

/// "#48213" and "48213" are the same order: receipts print the #, people type it with or without.
func cleanOrderNumber(_ n: String) -> String {
    let t = n.trimmingCharacters(in: .whitespacesAndNewlines)
    guard t.hasPrefix("#") else { return t }
    return String(t.dropFirst()).trimmingCharacters(in: .whitespaces)
}

/// Whole minutes for an ETA, never less than one.
func minutesFrom(_ seconds: Double?) -> Int { max(1, Int(((seconds ?? 0) / 60).rounded())) }

/// A gentle arc from a to b: what the map shows until a real route arrives (or if routing fails).
/// Bends to the left of travel by ~18% of its length.
func routeArc(_ a: LngLat, _ b: LngLat, steps: Int = 48) -> GeoPath {
    // Work in a locally square space so the bend looks the same in any direction.
    let k = cos((a.lat + b.lat) / 2 * .pi / 180)
    let ax = a.lng * k
    let bx = b.lng * k
    let dx = bx - ax
    let dy = b.lat - a.lat
    let cx = (ax + bx) / 2 - dy * 0.18
    let cy = (a.lat + b.lat) / 2 + dx * 0.18
    return (0...steps).map { i in
        let t = Double(i) / Double(steps)
        let u = 1 - t
        let x = u * u * ax + 2 * u * t * cx + t * t * bx
        let y = u * u * a.lat + 2 * u * t * cy + t * t * b.lat
        return LngLat(x / k, y)
    }
}
