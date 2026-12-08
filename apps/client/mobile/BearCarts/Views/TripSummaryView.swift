import SwiftUI

/// Trip facts plus the order the cart should collect, then the request button.
struct TripSummaryView: View {
    @Environment(TripStore.self) private var store
    // Errors wait for the first submit so nobody gets scolded for a field they haven't reached.
    @State private var submitted = false
    @FocusState private var focused: OrderField?

    private enum OrderField { case number, name }

    var body: some View {
        @Bindable var store = store
        let missing = missingFields
        VStack(alignment: .leading, spacing: 16) {
            if let route = store.route {
                Text("\(formatDistance(route.meters)) ride, arriving around \(clock(route.meters / cartSpeedMPS))")
                    .font(.subheadline)
                    .foregroundStyle(Color.inkSoft)
            }

            VStack(alignment: .leading, spacing: 10) {
                Text("Your order at \(store.pickup?.key.label ?? "")")
                    .font(.headline)
                    .foregroundStyle(Color.ink)
                    .accessibilityAddTraits(.isHeader)
                HStack(spacing: 10) {
                    field("Order number", text: $store.order.number, invalid: submitted && missing.contains(.number))
                        .keyboardType(.numbersAndPunctuation)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focused, equals: .number)
                        .submitLabel(.next)
                        .onSubmit { focused = .name }
                    field("Name", text: $store.order.name, invalid: submitted && missing.contains(.name))
                        .textContentType(.name)
                        .textInputAutocapitalization(.words)
                        .focused($focused, equals: .name)
                        .submitLabel(.go)
                        .onSubmit(submit)
                }
                if submitted {
                    ForEach(missing, id: \.self) { k in
                        Label(k == .number ? "Add the order number from your receipt." : "Add the name the order is under.",
                              systemImage: "exclamationmark.circle.fill")
                            .font(.footnote)
                            .foregroundStyle(Color.brandRed)
                    }
                }
            }

            Button(action: submit) {
                Group {
                    if store.requesting {
                        HStack(spacing: 8) {
                            ProgressView()
                            Text("Requesting cart…")
                        }
                    } else {
                        Label("Request cart", systemImage: "cart.fill")
                    }
                }
                .font(.headline)
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.glassProminent)
            .tint(.brandRed)
            .controlSize(.extraLarge)
            .disabled(store.requesting)
            .sensoryFeedback(.impact(weight: .medium), trigger: store.requesting) { _, now in now }

            if let error = store.requestError {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Color.brandRed)
            }
        }
    }

    private var missingFields: [OrderField] {
        var out: [OrderField] = []
        if cleanOrderNumber(store.order.number).isEmpty { out.append(.number) }
        if store.order.name.trimmingCharacters(in: .whitespaces).isEmpty { out.append(.name) }
        return out
    }

    private func submit() {
        submitted = true
        if let first = missingFields.first {
            focused = first
        } else {
            focused = nil
            Task { await store.request() }
        }
    }

    private func field(_ label: String, text: Binding<String>, invalid: Bool) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(invalid ? Color.brandRed : Color.inkFaint)
            TextField(label, text: text, prompt: Text(""))
                .accessibilityLabel(label)
                .font(.body)
                .foregroundStyle(Color.ink)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(.fill.tertiary, in: .rect(cornerRadius: 14))
        .overlay {
            RoundedRectangle(cornerRadius: 14).strokeBorder(invalid ? Color.brandRed : .clear, lineWidth: 1.5)
        }
        .accessibilityElement(children: .contain)
    }
}
