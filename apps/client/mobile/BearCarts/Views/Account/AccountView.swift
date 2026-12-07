import SwiftUI

/// The Account page: the profile someone can edit, the Google account they're signed in with,
/// and signing out or deleting the account. Edits apply on Done, like Contacts.
struct AccountView: View {
    @Environment(AccountStore.self) private var account
    @Environment(TripStore.self) private var trip
    @Environment(\.dismiss) private var dismiss
    @State private var draft: Profile
    @State private var confirmingSignOut = false
    @State private var confirmingDelete = false
    @FocusState private var focused: EditField?

    private enum EditField { case name, phone }

    init(profile: Profile) {
        _draft = State(initialValue: profile)
    }

    private var edited: Bool { draft != account.profile }
    private var problem: Profile.Problem? { draft.problem }
    private var deliveryLive: Bool {
        guard let status = trip.delivery?.update.status else { return false }
        return status != .arrived && status != .cancelled
    }

    var body: some View {
        NavigationStack {
            Form {
                header
                profileSection
                deliveriesSection
                signInSection
                deleteSection
            }
            .navigationTitle("Account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(role: .cancel) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(role: .confirm) {
                        account.save(draft)
                        dismiss()
                    }
                    .disabled(!edited || problem != nil)
                }
            }
            // Don't lose edits to a stray swipe.
            .interactiveDismissDisabled(edited)
            .confirmationDialog("Sign out of BearCarts?", isPresented: $confirmingSignOut, titleVisibility: .visible) {
                Button("Sign Out", role: .destructive) {
                    Task {
                        await trip.clearForSignOut()
                        await account.signOut()
                    }
                }
            } message: {
                Text(deliveryLive ? "Your cart request will be cancelled." : "You can sign back in with Google any time.")
            }
            .confirmationDialog("Delete your BearCarts account?", isPresented: $confirmingDelete, titleVisibility: .visible) {
                Button("Delete Account", role: .destructive) {
                    Task {
                        await trip.clearForSignOut()
                        await account.deleteAccount()
                    }
                }
            } message: {
                Text("This deletes your name, phone number and preferences, and signs you out. It can’t be undone.")
            }
        }
    }

    // MARK: Sections

    private var header: some View {
        Section {
            VStack(spacing: 10) {
                AvatarView(size: 84)
                VStack(spacing: 2) {
                    Text(draft.orderName.trimmingCharacters(in: .whitespaces).isEmpty ? (account.user?.name ?? "") : draft.orderName)
                        .font(.title2.weight(.bold))
                        .foregroundStyle(Color.ink)
                    Text(account.user?.email ?? "")
                        .font(.subheadline)
                        .foregroundStyle(Color.inkSoft)
                }
            }
            .frame(maxWidth: .infinity)
            .accessibilityElement(children: .combine)
        }
        .listRowBackground(Color.clear)
    }

    private var profileSection: some View {
        Section {
            LabeledContent("Name") {
                TextField("Name", text: $draft.orderName, prompt: Text("Required"))
                    .multilineTextAlignment(.trailing)
                    .textContentType(.name)
                    .textInputAutocapitalization(.words)
                    .submitLabel(.next)
                    .focused($focused, equals: .name)
                    .onSubmit { focused = .phone }
            }
            LabeledContent("Phone") {
                TextField("Phone", text: $draft.phone, prompt: Text("Optional"))
                    .multilineTextAlignment(.trailing)
                    .keyboardType(.phonePad)
                    .textContentType(.telephoneNumber)
                    .focused($focused, equals: .phone)
            }
        } header: {
            Text("Profile")
        } footer: {
            if let problem {
                Label(problem.message, systemImage: "exclamationmark.circle.fill")
                    .foregroundStyle(Color.brandRed)
            } else {
                Text("Your name is the one your orders are under at the dining spots. It fills in the order form. Your phone number is only for texts about your cart.")
            }
        }
    }

    private var deliveriesSection: some View {
        Section {
            Picker("Usual drop-off", selection: $draft.usualDropoffID) {
                Text("None").tag(String?.none)
                ForEach(trip.places) { place in
                    Text(place.key.name).tag(Optional(place.id))
                }
            }
            Toggle("Notify me when my cart arrives", isOn: $draft.notifyOnArrival)
                .tint(.brandGreen)
        } header: {
            Text("Deliveries")
        } footer: {
            Text("Your usual drop-off fills in each time you start a new trip.")
        }
    }

    private var signInSection: some View {
        Section {
            LabeledContent("Google account", value: account.user?.email ?? "")
            Button("Sign Out") { confirmingSignOut = true }
        } header: {
            Text("Sign-in")
        } footer: {
            Text("Your email comes from Google and can’t be changed here.")
        }
    }

    private var deleteSection: some View {
        Section {
            Button("Delete Account", role: .destructive) { confirmingDelete = true }
        } footer: {
            Text("BearCarts \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")")
                .frame(maxWidth: .infinity)
                .padding(.top, 12)
        }
    }
}
