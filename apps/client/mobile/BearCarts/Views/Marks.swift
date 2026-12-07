import SwiftUI

// The same circle and square appear on the map, in the fields and in the logo,
// so a trip reads the same everywhere: red circle = pickup, green square = drop-off.

/// Red circle with a white centre: the pickup.
struct PickupMark: View {
    var size: CGFloat = 14
    var done = false

    var body: some View {
        Circle()
            .fill(done ? Color.inkFaint : Color.brandRed)
            .overlay(Circle().fill(.white).padding(size * 0.32))
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

/// Green rounded square with a white centre: the drop-off.
struct DropoffMark: View {
    var size: CGFloat = 14
    var done = false

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.2)
            .fill(done ? Color.inkFaint : Color.brandGreen)
            .overlay(RoundedRectangle(cornerRadius: size * 0.06).fill(.white).padding(size * 0.32))
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

/// The dotted line joining the two marks.
struct DottedRail: View {
    var body: some View {
        GeometryReader { geo in
            Path { p in
                p.move(to: CGPoint(x: geo.size.width / 2, y: 0))
                p.addLine(to: CGPoint(x: geo.size.width / 2, y: geo.size.height))
            }
            .stroke(Color.inkFaint, style: StrokeStyle(lineWidth: 2, lineCap: .round, dash: [0.1, 5]))
        }
        .frame(width: 2)
        .accessibilityHidden(true)
    }
}

/// A trip in miniature: pickup circle, dotted rail, drop-off square.
struct Logo: View {
    var size: CGFloat = 26

    var body: some View {
        Canvas { ctx, s in
            let k = s.width / 28
            var rail = Path()
            rail.move(to: CGPoint(x: 8.5 * k, y: 19.5 * k))
            rail.addLine(to: CGPoint(x: 19.5 * k, y: 8.5 * k))
            ctx.stroke(rail, with: .color(.inkFaint), style: StrokeStyle(lineWidth: 2 * k, lineCap: .round, dash: [0.1 * k, 4 * k]))
            ctx.fill(Path(ellipseIn: CGRect(x: 2 * k, y: 16 * k, width: 10 * k, height: 10 * k)), with: .color(.brandRed))
            ctx.fill(Path(ellipseIn: CGRect(x: 5.2 * k, y: 19.2 * k, width: 3.6 * k, height: 3.6 * k)), with: .color(.white))
            ctx.fill(Path(roundedRect: CGRect(x: 16 * k, y: 2 * k, width: 10 * k, height: 10 * k), cornerRadius: 2 * k), with: .color(.brandGreen))
            ctx.fill(Path(roundedRect: CGRect(x: 19.2 * k, y: 5.2 * k, width: 3.6 * k, height: 3.6 * k), cornerRadius: 0.6 * k), with: .color(.white))
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// The floating brand pill at the top of the map.
struct BrandPill: View {
    var body: some View {
        HStack(spacing: 8) {
            Logo(size: 24)
            Text("BearCarts")
                .font(.headline.weight(.heavy))
                .foregroundStyle(Color.ink)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .glassEffect(.regular, in: .capsule)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}
