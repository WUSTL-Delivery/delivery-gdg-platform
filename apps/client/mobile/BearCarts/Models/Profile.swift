import Foundation

/// What a person can set about themselves. Everything else about the account comes from Google.
struct Profile: Codable, Equatable, Sendable {
    /// The name orders are under at the dining spots. Fills in the order form.
    var orderName = ""
    /// Optional. For texts about the cart, once the service sends them.
    var phone = ""
    /// Where their food usually goes. Fills in the drop-off for each new trip.
    var usualDropoffID: String?
    var notifyOnArrival = true

    /// A new account starts with the name on the Google account.
    static func new(for user: AuthUser) -> Profile {
        Profile(orderName: user.name)
    }

    var tripDefaults: TripDefaults {
        TripDefaults(name: orderName.trimmingCharacters(in: .whitespaces), dropoffID: usualDropoffID)
    }

    /// Why this profile can't be saved yet, or nil if it can.
    var problem: Problem? {
        if orderName.trimmingCharacters(in: .whitespaces).isEmpty { return .noName }
        if !phone.isEmpty, PhoneNumber.national(phone) == nil { return .badPhone }
        return nil
    }

    enum Problem: Equatable {
        case noName, badPhone

        var message: String {
            switch self {
            case .noName: "Add the name your orders are under."
            case .badPhone: "Enter a 10-digit US phone number, or leave it blank."
            }
        }
    }

    /// Tidied for saving: trimmed name, phone formatted like (314) 555-0123.
    var cleaned: Profile {
        var p = self
        p.orderName = orderName.trimmingCharacters(in: .whitespaces)
        p.phone = PhoneNumber.national(phone).map(PhoneNumber.format) ?? ""
        return p
    }
}

/// US phone numbers, typed any which way.
enum PhoneNumber {
    /// The 10 national digits, or nil if it isn't a US number. Accepts a leading 1 or +1.
    static func national(_ text: String) -> String? {
        var digits = text.filter(\.isNumber)
        if digits.count == 11, digits.hasPrefix("1") { digits.removeFirst() }
        guard digits.count == 10, let first = digits.first, first != "0", first != "1" else { return nil }
        return digits
    }

    /// (314) 555-0123
    static func format(_ national: String) -> String {
        let d = Array(national)
        return "(\(String(d[0..<3]))) \(String(d[3..<6]))-\(String(d[6..<10]))"
    }
}
