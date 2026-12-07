import RealityKit
import SwiftUI

/// The v1 cart in 3D, drawn in a small view pinned to its spot on the map.
///
/// Map annotations always face the screen, so this view's own camera copies the
/// map's tilt, and the cart turns by its heading relative to the map's. That way it
/// looks like it sits on the map, at a steady size like a map icon.
struct RobotView: View {
    /// Degrees clockwise from the top of the screen.
    var yaw: Double
    /// The map camera's pitch, in degrees (0 = straight down).
    var pitch: Double
    var lidOpen: Bool

    @State private var scene = RobotScene()

    var body: some View {
        RealityView { content in
            content.camera = .virtual
            await scene.load(into: content)
        } update: { _ in
            scene.pose(yaw: yaw, pitch: pitch)
            scene.setLid(open: lidOpen)
        }
        .accessibilityHidden(true)
    }
}

@MainActor
private final class RobotScene {
    private let pivot = Entity()
    private let camera = PerspectiveCamera()
    private var lid: Entity?
    private var lidClosed: Transform?
    private var lidIsOpen = false

    /// Matches LID_OPEN_ANGLE in src/robot/constants.ts.
    private static let lidOpenAngle: Float = 110 * .pi / 180
    private static let cameraDistance: Float = 3.4

    func load(into content: some RealityViewContentProtocol) async {
        do {
            let robot = try await Entity(named: "robot")
            // Fit the cart into a 1-unit box centred on the origin, whatever units the export used.
            let bounds = robot.visualBounds(relativeTo: nil)
            let length = max(bounds.extents.x, bounds.extents.z, 0.001)
            robot.scale = SIMD3(repeating: 1 / length)
            robot.position = -bounds.center / length
            pivot.addChild(robot)
            lid = robot.findEntity(named: "lid")
            lidClosed = lid?.transform
        } catch {
            print("Couldn't load robot.usdz:", error)
        }
        content.add(pivot)

        camera.camera.fieldOfViewInDegrees = 28
        content.add(camera)

        let sun = DirectionalLight()
        sun.light.intensity = 4000
        sun.look(at: .zero, from: [0.8, 2, 1.2], relativeTo: nil)
        content.add(sun)

        let fill = DirectionalLight()
        fill.light.intensity = 1500
        fill.look(at: .zero, from: [-1, 1.5, -0.6], relativeTo: nil)
        content.add(fill)
    }

    func pose(yaw: Double, pitch: Double) {
        // The cart drives toward -Z; turning clockwise seen from above is a negative turn about +Y.
        pivot.orientation = simd_quatf(angle: Float(-yaw * .pi / 180), axis: [0, 1, 0])
        let elevation = Float((90 - min(max(pitch, 0), 80)) * .pi / 180)
        let d = Self.cameraDistance
        camera.look(at: .zero, from: [0, d * sin(elevation), d * cos(elevation)], upVector: [0, 0, -1], relativeTo: nil)
    }

    /// Swing the lid open while the cart's being loaded, and shut it after.
    func setLid(open: Bool) {
        guard let lid, let closed = lidClosed, open != lidIsOpen else { return }
        lidIsOpen = open
        var target = closed
        if open { target.rotation = closed.rotation * simd_quatf(angle: Self.lidOpenAngle, axis: [1, 0, 0]) }
        lid.move(to: target, relativeTo: lid.parent, duration: 0.8, timingFunction: .easeInOut)
    }
}
