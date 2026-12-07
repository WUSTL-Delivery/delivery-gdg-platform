import SwiftUI

/// The whole app: the campus map, the brand pill, and the trip sheet over the map.
struct ContentView: View {
    @Environment(TripStore.self) private var store
    @Environment(AccountStore.self) private var account
    @State private var detent: PresentationDetent = Self.compact
    @State private var sheetHeight: CGFloat = 0

    private static let compact = PresentationDetent.height(290)
    private static let half = PresentationDetent.fraction(0.6)

    var body: some View {
        GeometryReader { geo in
            // The map's own controls sit below the brand and account row.
            CampusMapView(sheetInset: min(sheetHeight, geo.size.height - 200), topInset: geo.safeAreaInsets.top + 52)
                .ignoresSafeArea()
                .overlay(alignment: .top) {
                    HStack {
                        BrandPill()
                        Spacer()
                        AccountButton()
                    }
                    .padding(.horizontal, 16)
                    .padding(.top, 4)
                }
        }
        .sheet(isPresented: .constant(true)) {
            TripSheet()
                .environment(store)
                .environment(account)
                .presentationDetents([Self.compact, Self.half, .large], selection: $detent)
                .presentationBackgroundInteraction(.enabled(upThrough: Self.half))
                .presentationDragIndicator(.visible)
                .interactiveDismissDisabled()
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { sheetHeight = $0 }
                .sensoryFeedback(.selection, trigger: store.pickupID)
                .sensoryFeedback(.selection, trigger: store.dropoffID)
        }
        .onChange(of: store.mode) { detent = preferredDetent }
        .onChange(of: store.inspectID) { detent = preferredDetent }
    }

    /// Open the sheet as far as each step needs: searching wants the whole screen, planning wants the map.
    private var preferredDetent: PresentationDetent {
        switch store.mode {
        case .search: .large
        case .review, .tracking: store.inspected == nil ? Self.half : Self.compact
        case .plan: Self.compact
        }
    }
}
