import CoreLocation
import MapKit
import SwiftUI

/// The campus on Apple Maps: a pin for each place with food, the trip's route, and the cart while it drives.
struct CampusMapView: View {
    @Environment(TripStore.self) private var store
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    /// How much of the bottom of the screen the sheet covers, so the map frames things above it.
    var sheetInset: CGFloat
    /// The status bar's height. The map runs under it, but its controls shouldn't.
    var topInset: CGFloat

    @State private var position: MapCameraPosition = .rect(mapRect(campusBounds))
    @State private var camera: MapCamera?
    @State private var motion = RobotMotion()
    @State private var locationManager = CLLocationManager()

    private static let routeRed = Color(.sRGB, red: 0xA5 / 255, green: 0x14 / 255, blue: 0x17 / 255)
    private static let routeGreen = Color(.sRGB, red: 0x2F / 255, green: 0x6B / 255, blue: 0x4F / 255)

    /// Tilt while tracking, so the 3D cart reads as a cart and not a white blob.
    private static let trackingPitch = 50.0
    private static let bounds = MapCameraBounds(
        centerCoordinateBounds: MKCoordinateRegion(mapRect(panLimit)),
        minimumDistance: 150,
        maximumDistance: 7000
    )

    var body: some View {
        let status = store.delivery?.update.status
        TimelineView(.animation(minimumInterval: 1.0 / 30, paused: status == nil)) { timeline in
            Map(position: $position, bounds: Self.bounds, interactionModes: [.pan, .zoom]) {
                UserAnnotation()
                routes
                pins
                if let status, let pose = motion.pose(at: timeline.date) {
                    Annotation("", coordinate: pose.coordinate, anchor: .center) {
                        RobotView(yaw: pose.heading - (camera?.heading ?? 0), pitch: camera?.pitch ?? 0, lidOpen: status == .loading)
                            .frame(width: 92, height: 92)
                            .allowsHitTesting(false)
                    }
                    .annotationTitles(.hidden)
                }
            }
        }
        .mapStyle(.standard(elevation: .realistic, emphasis: .muted, pointsOfInterest: .excludingAll))
        .mapControls {
            MapUserLocationButton()
            MapCompass()
        }
        .safeAreaPadding(.bottom, sheetInset)
        .safeAreaPadding(.top, topInset)
        .onMapCameraChange(frequency: .continuous) { camera = $0.camera }
        .onChange(of: frameKey, initial: true) { frame() }
        .onChange(of: store.delivery?.update.fix) { _, fix in motion.ingest(fix) }
        .task { locationManager.requestWhenInUseAuthorization() }
    }

    // MARK: Content

    @MapContentBuilder private var pins: some MapContent {
        // During a delivery, other buildings are just noise.
        let tracking = store.delivery != nil
        ForEach(store.places.filter { !tracking || $0.id == store.pickupID || $0.id == store.dropoffID }) { place in
            Annotation(place.key.label, coordinate: place.coordinate, anchor: .center) {
                PlacePin(role: role(of: place), inspected: store.inspectID == place.id)
                    .onTapGesture { tap(place) }
                    .accessibilityLabel(place.key.name)
                    .accessibilityAddTraits(.isButton)
            }
        }
    }

    @MapContentBuilder private var routes: some MapContent {
        if let update = store.delivery?.update {
            if let legs = update.legs, update.status != .arrived, update.status != .cancelled {
                // The run to the pickup is a quiet dashed line.
                if update.status == .assigning || update.status == .toPickup {
                    let approach = remainingPath(legs.toPickup, update.status == .toPickup ? update.progress : 0)
                    if approach.count > 1 {
                        MapPolyline(coordinates: approach.map(\.coordinate))
                            .stroke(Color.ink.opacity(0.55), style: StrokeStyle(lineWidth: 3.5, lineCap: .round, lineJoin: .round, dash: [0.1, 7]))
                    }
                }
                // The food's trip is the same red-to-green line as the preview, trimmed as the cart drives.
                let delivering = update.status == .toDropoff
                let food = delivering ? remainingPath(legs.toDropoff, update.progress) : legs.toDropoff
                // Keep each colour pinned to its spot on the route while the front of the line is trimmed away.
                let done = delivering ? min(0.99, update.progress / max(pathMeters(legs.toDropoff), 1)) : 0
                if food.count > 1 { routeLine(food, from: done) }
            }
        } else if let route = store.route {
            routeLine(route.path, from: 0)
        }
    }

    @MapContentBuilder private func routeLine(_ path: GeoPath, from done: Double) -> some MapContent {
        let coords = path.map(\.coordinate)
        MapPolyline(coordinates: coords)
            .stroke(.white, style: StrokeStyle(lineWidth: 9, lineCap: .round, lineJoin: .round))
        // MapPolyline doesn't draw gradients along a line, so the red-to-green fade is short solid pieces.
        let pieces = split(path, into: Self.routePieces)
        ForEach(pieces.indices, id: \.self) { i in
            let t = done + (1 - done) * (Double(i) + 0.5) / Double(pieces.count)
            MapPolyline(coordinates: pieces[i].map(\.coordinate))
                .stroke(Self.routeRed.mix(with: Self.routeGreen, by: t), style: StrokeStyle(lineWidth: 5, lineCap: .round, lineJoin: .round))
        }
    }

    private static let routePieces = 24

    /// Cuts a path into pieces of equal length.
    private func split(_ path: GeoPath, into count: Int) -> [GeoPath] {
        let cum = cumulativeMeters(path)
        let total = cum.last ?? 0
        guard total > 0, path.count > 1 else { return [path] }
        return (0..<count).map { i in
            let d0 = total * Double(i) / Double(count)
            let d1 = total * Double(i + 1) / Double(count)
            let inside = path.indices.filter { cum[$0] > d0 && cum[$0] < d1 }.map { path[$0] }
            return [pointAlong(path, d0, cum: cum).lngLat] + inside + [pointAlong(path, d1, cum: cum).lngLat]
        }
    }

    // MARK: Behaviour

    private func role(of place: KeyNodeEntry) -> PlacePin.Role {
        place.id == store.pickupID ? .pickup : place.id == store.dropoffID ? .dropoff : .none
    }

    private func tap(_ place: KeyNodeEntry) {
        // The trip is locked in once a cart's on its way.
        guard store.delivery == nil else { return }
        // Mid-search, a pin tap answers the field being edited.
        if store.editing != nil {
            store.choose(place.id)
        } else {
            store.inspect(store.inspectID == place.id ? nil : place.id)
        }
    }

    /// Everything that changes what the map should be framing.
    private var frameKey: [String] {
        [
            store.editing == nil ? "" : "editing",
            store.pickupID ?? "",
            store.dropoffID ?? "",
            "\(store.places.count)",
            "\(Int(sheetInset / 40))",
            store.delivery?.update.status.rawValue ?? "",
            store.delivery?.update.legs == nil ? "" : "legs",
        ]
    }

    /// Frame whatever matters right now: every pin before a trip starts, the trip once it has ends,
    /// and the cart's current job while a delivery is live. Ported from the effect in CampusMap.tsx.
    private func frame() {
        guard !store.places.isEmpty, store.editing == nil else { return }
        let status = store.delivery?.update.status
        let pitch = status == nil ? 0 : Self.trackingPitch
        let animation: Animation? = reduceMotion ? nil : .smooth(duration: 0.8)
        let ends = [store.pickup, store.dropoff].compactMap { $0 }

        // A single spot: the only end picked so far, or where the cart is parked (loading, or done).
        let spot = status == .loading ? store.pickup : status == .arrived ? store.dropoff : (status == nil && ends.count == 1 ? ends[0] : nil)
        if let spot {
            withAnimation(animation) {
                position = .camera(MapCamera(centerCoordinate: spot.coordinate, distance: status == nil ? 1100 : 500, heading: 0, pitch: pitch))
            }
            return
        }

        let points: GeoPath
        if let status, let legs = store.delivery?.update.legs {
            points = status == .toDropoff ? legs.toDropoff : legs.toPickup + legs.toDropoff
        } else {
            points = (ends.isEmpty ? store.places : ends).map(\.lngLat)
        }
        guard !points.isEmpty else { return }
        let rect = paddedRect(points)
        withAnimation(animation) {
            if status == nil {
                position = .rect(rect)
            } else {
                // A tilted view can't be set from a rect, so turn the rect into a camera distance.
                let meters = max(rect.width, rect.height) * MKMetersPerMapPointAtLatitude(rect.origin.coordinate.latitude)
                let center = MKMapPoint(x: rect.midX, y: rect.midY).coordinate
                position = .camera(MapCamera(centerCoordinate: center, distance: max(650, meters * 3.4), heading: 0, pitch: pitch))
            }
        }
    }
}

/// A key node on the map: a glass bubble with a fork and knife, or the trip's red circle / green square.
struct PlacePin: View {
    enum Role { case none, pickup, dropoff }

    var role: Role
    var inspected: Bool

    var body: some View {
        Group {
            switch role {
            case .pickup:
                PickupMark(size: 24)
                    .padding(3)
                    .background(.white, in: .circle)
            case .dropoff:
                DropoffMark(size: 24)
                    .padding(3)
                    .background(.white, in: .rect(cornerRadius: 7))
            case .none:
                Image(systemName: "fork.knife")
                    .font(.system(size: 13, weight: .bold))
                    .foregroundStyle(Color.brandRed)
                    .frame(width: 30, height: 30)
                    .glassEffect(.regular.interactive(), in: .circle)
            }
        }
        .shadow(color: .black.opacity(0.18), radius: 4, y: 2)
        .scaleEffect(inspected ? 1.3 : 1)
        .animation(.spring(duration: 0.3, bounce: 0.4), value: inspected)
        // A comfortable tap target even for the small marks.
        .frame(width: 44, height: 44)
        .contentShape(.rect)
    }
}

// MARK: Geometry helpers

private func mapRect(_ b: Bounds) -> MKMapRect {
    let nw = MKMapPoint(CLLocationCoordinate2D(latitude: b.north, longitude: b.west))
    let se = MKMapPoint(CLLocationCoordinate2D(latitude: b.south, longitude: b.east))
    return MKMapRect(x: nw.x, y: nw.y, width: se.x - nw.x, height: se.y - nw.y)
}

/// The smallest rect holding every point, with room around it for pins and labels.
private func paddedRect(_ points: GeoPath) -> MKMapRect {
    let mapPoints = points.map { MKMapPoint($0.coordinate) }
    let minX = mapPoints.map(\.x).min()!, maxX = mapPoints.map(\.x).max()!
    let minY = mapPoints.map(\.y).min()!, maxY = mapPoints.map(\.y).max()!
    // At least ~250 m across, so two neighbouring buildings don't zoom in absurdly far.
    let minSize = 250 / MKMetersPerMapPointAtLatitude(points[0].lat)
    let w = max(maxX - minX, minSize), h = max(maxY - minY, minSize)
    let cx = (minX + maxX) / 2, cy = (minY + maxY) / 2
    let pw = w * 1.35, ph = h * 1.35
    return MKMapRect(x: cx - pw / 2, y: cy - ph / 2, width: pw, height: ph)
}
