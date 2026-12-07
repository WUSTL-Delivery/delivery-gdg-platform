import CoreLocation

/// Glides the cart between GPS fixes instead of jumping: each new fix starts a move from wherever
/// the cart is drawn now, timed to the gap between fixes. Ported from MovingRobot in RobotLayer.tsx.
@MainActor
final class RobotMotion {
    struct Pose {
        var lng: Double
        var lat: Double
        /// Degrees clockwise from north. Not wrapped, so turns interpolate the short way.
        var heading: Double

        var coordinate: CLLocationCoordinate2D { CLLocationCoordinate2D(latitude: lat, longitude: lng) }
    }

    private var from: Pose?
    private var to: Pose?
    private var startedAt = Date.distantPast
    private var duration: TimeInterval = 0.001
    private var fixAt: Date?

    func ingest(_ fix: RobotFix?) {
        guard let fix else {
            from = nil
            to = nil
            fixAt = nil
            return
        }
        let now = Date.now
        guard let lastFix = fixAt, to != nil else {
            let at = Pose(lng: fix.lng, lat: fix.lat, heading: fix.heading)
            (from, to, startedAt, duration, fixAt) = (at, at, now, 0.001, fix.at)
            return
        }
        guard fix.at != lastFix, let here = pose(at: now) else { return }
        from = here
        to = Pose(lng: fix.lng, lat: fix.lat, heading: here.heading + Self.turn(here.heading, fix.heading))
        startedAt = now
        duration = min(max(fix.at.timeIntervalSince(lastFix), 0.1), 2)
        fixAt = fix.at
    }

    func pose(at date: Date) -> Pose? {
        guard let from, let to else { return nil }
        let t = min(1, max(0, date.timeIntervalSince(startedAt) / duration))
        // Corners turn quicker than straights, so the cart faces its new direction early.
        let th = min(1, t * 2)
        return Pose(
            lng: from.lng + (to.lng - from.lng) * t,
            lat: from.lat + (to.lat - from.lat) * t,
            heading: from.heading + (to.heading - from.heading) * th
        )
    }

    /// Shortest signed turn from a to b, in degrees.
    private static func turn(_ a: Double, _ b: Double) -> Double {
        (b - a + 540).truncatingRemainder(dividingBy: 360) - 180
    }
}
