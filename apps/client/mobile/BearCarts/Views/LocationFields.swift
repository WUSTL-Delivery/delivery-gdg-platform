import SwiftUI

/// The Lyft-style pair: a red circle for pickup, a green square for drop-off, joined by a dotted rail.
struct LocationFields: View {
    @Environment(TripStore.self) private var store
    @FocusState private var focused: Field?

    var body: some View {
        HStack(spacing: 12) {
            VStack(spacing: 6) {
                PickupMark()
                DottedRail().frame(height: 34)
                DropoffMark()
            }
            VStack(spacing: 8) {
                row(.pickup, label: "Pickup", placeholder: "Search food spots")
                row(.dropoff, label: "Drop-off", placeholder: "Search buildings")
            }
            if let pickup = store.pickup, let dropoff = store.dropoff, dropoff.key.kind == .food, pickup.key.kind == .food,
               store.editing == nil {
                Button {
                    store.swap()
                } label: {
                    Image(systemName: "arrow.up.arrow.down")
                        .font(.body.weight(.semibold))
                        .frame(width: 22, height: 22)
                }
                .buttonStyle(.glass)
                .buttonBorderShape(.circle)
                .accessibilityLabel("Swap pickup and drop-off")
            }
        }
        // Follow the store: focus the field being edited, and let go (closing the keyboard) when done.
        .onAppear { focused = store.editing }
        .onChange(of: store.editing) { _, editing in focused = editing }
        .onChange(of: focused) { _, field in
            if let field, store.editing != field { store.startEditing(field) }
        }
    }

    private func row(_ field: Field, label: String, placeholder: String) -> some View {
        let place = field == .pickup ? store.pickup : store.dropoff
        let isEditing = store.editing == field
        let text = Binding(
            get: { isEditing ? store.query : (place?.key.name ?? "") },
            set: { if store.editing == field { store.query = $0 } }
        )
        return HStack(spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text(label)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Color.inkFaint)
                TextField(isEditing && place != nil ? place!.key.name : placeholder, text: text)
                    .font(.body)
                    .foregroundStyle(Color.ink)
                    .focused($focused, equals: field)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.go)
                    .onSubmit {
                        if let first = store.results.first { store.choose(first.id) }
                    }
                    .accessibilityLabel(label)
            }
            if place != nil, !isEditing {
                Button {
                    store.setPoint(field, nil)
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .symbolRenderingMode(.hierarchical)
                        .foregroundStyle(Color.inkFaint)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear \(label.lowercased())")
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(.fill.tertiary, in: .rect(cornerRadius: 14))
        .overlay {
            RoundedRectangle(cornerRadius: 14)
                .strokeBorder(isEditing ? (field == .pickup ? Color.brandRed : Color.brandGreen) : .clear, lineWidth: 1.5)
        }
    }
}

/// Places matching what's typed, best first.
struct SuggestionsList: View {
    @Environment(TripStore.self) private var store

    var body: some View {
        let results = store.results
        // Once the other end is set, show how far each option is from it.
        let otherEnd = store.editing == .pickup ? store.dropoff : store.pickup
        if results.isEmpty {
            Text("Nothing on campus matches “\(store.query.trimmingCharacters(in: .whitespaces))”. Try a building, café or food.")
                .font(.subheadline)
                .foregroundStyle(Color.inkSoft)
        } else {
            LazyVStack(spacing: 0) {
                ForEach(results) { place in
                    Button {
                        store.choose(place.id)
                    } label: {
                        HStack(spacing: 12) {
                            mark(for: place)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(place.key.name)
                                    .font(.body.weight(.semibold))
                                    .foregroundStyle(Color.ink)
                                Text(place.key.venues.joined(separator: ", "))
                                    .font(.subheadline)
                                    .foregroundStyle(Color.inkSoft)
                                    .lineLimit(1)
                            }
                            Spacer(minLength: 8)
                            Text(otherEnd.flatMap { $0.id == place.id ? nil : formatDistance(tripEstimate($0.lngLat, place.lngLat).meters) } ?? place.key.area)
                                .font(.footnote)
                                .foregroundStyle(Color.inkFaint)
                        }
                        .padding(.vertical, 10)
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                    Divider()
                }
            }
        }
    }

    @ViewBuilder private func mark(for place: KeyNodeEntry) -> some View {
        if place.id == store.pickupID {
            PickupMark(size: 16)
        } else if place.id == store.dropoffID {
            DropoffMark(size: 16)
        } else {
            Image(systemName: "fork.knife.circle.fill")
                .font(.title3)
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(Color.inkSoft)
                .frame(width: 16)
        }
    }
}
