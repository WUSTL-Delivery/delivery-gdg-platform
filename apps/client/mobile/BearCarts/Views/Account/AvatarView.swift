import SwiftUI

/// The person's Google photo, or their initials on WashU red until there is one.
struct AvatarView: View {
    @Environment(AccountStore.self) private var account
    var size: CGFloat = 36

    var body: some View {
        Group {
            if let url = account.user?.photoURL {
                AsyncImage(url: url) { image in
                    image.resizable().scaledToFill()
                } placeholder: {
                    initials
                }
            } else {
                initials
            }
        }
        .frame(width: size, height: size)
        .clipShape(.circle)
        .accessibilityHidden(true)
    }

    private var initials: some View {
        Circle()
            .fill(Color.brandRed.gradient)
            .overlay {
                Text(account.initials)
                    .font(.system(size: size * 0.4, weight: .semibold, design: .rounded))
                    .foregroundStyle(.white)
            }
    }
}

/// The round button on the map that opens the Account page.
struct AccountButton: View {
    @Environment(AccountStore.self) private var account

    var body: some View {
        Button {
            account.showingAccount = true
        } label: {
            AvatarView(size: 34)
        }
        .buttonStyle(.glass)
        .buttonBorderShape(.circle)
        .accessibilityLabel("Account")
        .accessibilityValue(account.displayName)
    }
}
