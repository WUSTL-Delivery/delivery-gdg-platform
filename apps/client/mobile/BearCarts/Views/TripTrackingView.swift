import SwiftUI

/// The live delivery: the two stops on the same rail as the From/To fields, with the rail
/// filling in as the food travels, and what the cart is doing at each.
struct TripTrackingView: View {
    @Environment(TripStore.self) private var store

    var body: some View {
        if let update = store.delivery?.update, let pickup = store.pickup, let dropoff = store.dropoff {
            content(update, pickup, dropoff)
        }
    }

    private func content(_ u: DeliveryUpdate, _ pickup: KeyNodeEntry, _ dropoff: KeyNodeEntry) -> some View {
        let pickedUp = u.status == .toDropoff || u.status == .arrived
        let delivered = u.status == .arrived
        let travelled = delivered ? 1 : (u.status == .toDropoff ? u.legs.map { u.progress / max(pathMeters($0.toDropoff), 1) } ?? 0 : 0)

        return VStack(alignment: .leading, spacing: 18) {
            HStack(spacing: 12) {
                VStack(spacing: 6) {
                    PickupMark(size: 16, done: pickedUp)
                    ProgressRail(fraction: travelled).frame(height: 40)
                    DropoffMark(size: 16, done: delivered)
                }
                VStack(alignment: .leading, spacing: 18) {
                    stop(pickup.key.name, note: pickupNote(u))
                    stop(dropoff.key.name, note: dropoffNote(u, delivered))
                }
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Order #\(cleanOrderNumber(store.order.number)) for \(store.order.name.trimmingCharacters(in: .whitespaces))\(u.robot.map { ", on \($0.name)" } ?? "")")
                    .font(.subheadline)
                    .foregroundStyle(Color.ink)
                Text("Simulated delivery for testing. No real cart is moving.")
                    .font(.footnote)
                    .foregroundStyle(Color.inkFaint)
            }

            if let qr = u.qrCode, u.status != .cancelled {
                // Once the cart is here, the code is the next thing to do, so it grows.
                handoff(qr, ready: delivered)
            }

            if delivered {
                Button {
                    store.reset()
                } label: {
                    Label("Done", systemImage: "checkmark")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.glassProminent)
                .tint(.brandGreen)
                .controlSize(.extraLarge)
            } else if u.status == .assigning || u.status == .toPickup {
                Button(role: .cancel) {
                    Task { await store.cancel() }
                } label: {
                    Text("Cancel request")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.glass)
                .controlSize(.extraLarge)
            }
        }
        .animation(.smooth, value: u.status)
        .sensoryFeedback(.success, trigger: delivered) { _, now in now }
        .sensoryFeedback(.selection, trigger: u.status)
    }

    private func stop(_ name: String, note: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(name)
                .font(.body.weight(.semibold))
                .foregroundStyle(Color.ink)
            Text(note)
                .font(.subheadline)
                .foregroundStyle(Color.inkSoft)
                .contentTransition(.numericText())
        }
        .accessibilityElement(children: .combine)
    }

    private func pickupNote(_ u: DeliveryUpdate) -> String {
        switch u.status {
        case .assigning: "Waiting for a cart"
        case .toPickup: "Cart gets there in \(minutesFrom(u.pickupEtaSeconds)) min"
        case .loading: "Loading your order now"
        default: "Picked up"
        }
    }

    private func dropoffNote(_ u: DeliveryUpdate, _ delivered: Bool) -> String {
        if delivered { return "Delivered. Your food is in the cart." }
        if let eta = u.dropoffEtaSeconds { return "Arrives around \(clock(eta))" }
        return "Arrival time shows once a cart is chosen"
    }

    private func handoff(_ qr: String, ready: Bool) -> some View {
        let layout = ready ? AnyLayout(VStackLayout(spacing: 14)) : AnyLayout(HStackLayout(alignment: .center, spacing: 14))
        return layout {
            QRCodeView(value: qr)
                .padding(10)
                .background(.white, in: .rect(cornerRadius: 14))
                .frame(width: ready ? 220 : 104, height: ready ? 220 : 104)
            VStack(alignment: ready ? .center : .leading, spacing: 4) {
                Label(ready ? "Scan to collect your food" : "Your handoff code", systemImage: "qrcode")
                    .font(.headline)
                    .foregroundStyle(Color.ink)
                Text(ready
                     ? "Hold this code up to the cart’s camera to finish the delivery."
                     : "When the cart arrives, show it this code to finish the delivery.")
                    .font(.subheadline)
                    .foregroundStyle(Color.inkSoft)
                    .multilineTextAlignment(ready ? .center : .leading)
            }
        }
        .frame(maxWidth: .infinity, alignment: ready ? .center : .leading)
        .padding(14)
        .glassEffect(.regular, in: .rect(cornerRadius: 22))
    }
}

/// The rail between the two stops, filling in solid as the food travels.
private struct ProgressRail: View {
    var fraction: Double

    var body: some View {
        DottedRail()
            .overlay(alignment: .top) {
                GeometryReader { geo in
                    Capsule()
                        .fill(Color.brandGreen)
                        .frame(width: 3, height: geo.size.height * min(max(fraction, 0), 1))
                        .frame(maxWidth: .infinity)
                }
            }
            .frame(width: 3)
            .animation(.linear(duration: 0.5), value: fraction)
    }
}
