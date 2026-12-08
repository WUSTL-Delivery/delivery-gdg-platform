import SwiftUI

/// The bottom sheet. Walks through picking, reviewing, requesting and tracking a trip.
struct TripSheet: View {
    @Environment(TripStore.self) private var store
    @Environment(AccountStore.self) private var account

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                header
                content
            }
            .padding(.horizontal, 20)
            .padding(.top, 22)
            .padding(.bottom, 24)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .animation(.smooth(duration: 0.3), value: store.mode)
        .animation(.smooth(duration: 0.3), value: store.inspectID)
        // Presented from here because this sheet is already on top of the map.
        .sheet(isPresented: Bindable(account).showingAccount) {
            AccountView(profile: account.profile)
                .environment(account)
                .environment(store)
        }
    }

    private var header: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(title)
                .font(.title2.weight(.bold))
                .foregroundStyle(Color.ink)
                .contentTransition(.opacity)
                .accessibilityAddTraits(.isHeader)
            Spacer()
            if store.mode == .search {
                Button("Cancel") { store.stopEditing() }
                    .buttonStyle(.glass)
            }
        }
    }

    @ViewBuilder private var content: some View {
        switch store.mode {
        case .tracking:
            TripTrackingView()
        case .search:
            LocationFields()
            SuggestionsList()
        case .review, .plan:
            if let place = store.inspected {
                PlaceCard(place: place)
            } else {
                LocationFields()
                if store.mode == .review {
                    TripSummaryView()
                } else {
                    Text("Type a place, or tap a pin on the map.")
                        .font(.subheadline)
                        .foregroundStyle(Color.inkSoft)
                }
            }
        }
    }

    private var title: String {
        switch store.mode {
        case .tracking:
            guard let update = store.delivery?.update, let pickup = store.pickup else { return "" }
            return trackingTitle(update, pickup)
        case .review:
            if let inspected = store.inspected { return inspected.key.name }
            return "\(rideMinutes(store.route?.meters ?? 0)) min by cart"
        case .plan, .search:
            if store.mode == .plan, let inspected = store.inspected { return inspected.key.name }
            return store.editing == .dropoff || (store.editing == nil && store.pickup != nil)
                ? "Where should it go?"
                : "Where’s the food coming from?"
        }
    }

    /// What a live delivery is up to, as a headline.
    private func trackingTitle(_ update: DeliveryUpdate, _ pickup: KeyNodeEntry) -> String {
        switch update.status {
        case .assigning: "Finding a cart"
        case .toPickup: "Cart heading to \(pickup.key.label)"
        case .loading: "Loading your order"
        case .toDropoff: "Arriving in \(minutesFrom(update.dropoffEtaSeconds)) min"
        case .arrived: "Your food is here"
        case .cancelled: "Request cancelled"
        }
    }
}

/// What's in a building, and buttons to make it either end of the trip. Opens when a pin is tapped.
struct PlaceCard: View {
    @Environment(TripStore.self) private var store
    let place: KeyNodeEntry

    var body: some View {
        let isPickup = place.id == store.pickupID
        let isDropoff = place.id == store.dropoffID
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 4) {
                    Label(place.key.area, systemImage: "fork.knife")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.inkSoft)
                    Text(place.key.venues.joined(separator: ", "))
                        .font(.body)
                        .foregroundStyle(Color.ink)
                }
                Spacer()
                Button {
                    store.inspect(nil)
                } label: {
                    Image(systemName: "xmark")
                        .font(.body.weight(.semibold))
                        .frame(width: 22, height: 22)
                }
                .buttonStyle(.glass)
                .buttonBorderShape(.circle)
                .accessibilityLabel("Close")
            }
            HStack(spacing: 10) {
                Button {
                    store.setPoint(.pickup, place.id)
                } label: {
                    Label(isPickup ? "Pickup spot" : "Pick up here", systemImage: "takeoutbag.and.cup.and.straw.fill")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.glassProminent)
                .tint(.brandRed)
                .disabled(isPickup || place.key.kind != .food)

                Button {
                    store.setPoint(.dropoff, place.id)
                } label: {
                    Label(isDropoff ? "Drop-off spot" : "Drop off here", systemImage: "mappin.and.ellipse")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.glassProminent)
                .tint(.brandGreen)
                .disabled(isDropoff)
            }
            .controlSize(.large)
        }
    }
}
